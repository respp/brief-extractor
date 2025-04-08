package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/respp/brief-extractor/internal/brief"
	"github.com/respp/brief-extractor/internal/drive"
	"github.com/respp/brief-extractor/internal/extract"
	"github.com/respp/brief-extractor/internal/gemini"
	"github.com/respp/brief-extractor/internal/server"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	svc := &extract.Service{Model: model(log), Files: files(log), Log: log}
	addr := env("ADDR", "127.0.0.1:8080")
	srv := &http.Server{
		Addr:              addr,
		Handler:           server.New(svc, log),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Info("listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
}

func model(log *slog.Logger) extract.Model {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		log.Warn("GEMINI_API_KEY not set: using the canned demo model")
		return demoModel{}
	}
	return &gemini.Client{
		APIKey: key,
		Model:  env("GEMINI_MODEL", "gemini-1.5-flash"),
		Schema: brief.Schema(),
		System: "You extract campaign briefs into JSON. Never invent values that are not in the brief.",
		HTTP:   &http.Client{Timeout: 30 * time.Second},
	}
}

func files(log *slog.Logger) extract.Attachments {
	tok := os.Getenv("DRIVE_ACCESS_TOKEN")
	if tok == "" {
		dir := env("FILES_DIR", "data/files")
		log.Warn("DRIVE_ACCESS_TOKEN not set: storing originals on disk", "dir", dir)
		return drive.Dir{Path: dir}
	}
	return &drive.Client{
		FolderID: os.Getenv("DRIVE_FOLDER_ID"),
		Token:    func(context.Context) (string, error) { return tok, nil },
		HTTP:     &http.Client{Timeout: 30 * time.Second},
	}
}

// demoModel answers the same brief every time, so the service runs with no keys.
type demoModel struct{}

func (demoModel) Generate(context.Context, string) (string, error) {
	return `{"client":"Demo Client","campaign":"Demo campaign","start_date":"2024-09-01","end_date":"2024-09-30","budget":{"amount":1000,"currency":"USD"},"channels":["search"],"audience":"demo"}`, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
