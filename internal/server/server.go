// Package server exposes the pipeline over HTTP.
package server

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/respp/brief-extractor/internal/extract"
	"github.com/respp/brief-extractor/internal/gemini"
)

const maxBody = 1 << 20 // 1 MiB: briefs are text, not decks

func New(svc *extract.Service, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /briefs", func(w http.ResponseWriter, r *http.Request) {
		name, ctype, data, err := readUpload(w, r)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		rec, err := svc.Process(r.Context(), name, ctype, data)
		switch {
		case err == nil:
			writeJSON(w, http.StatusCreated, rec)
		case errors.Is(err, extract.ErrInvalidOutput), errors.Is(err, gemini.ErrBlocked):
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
		case isUpstream(err):
			log.Error("upstream", "err", err)
			writeErr(w, http.StatusBadGateway, "model unavailable, try again later")
		default:
			log.Error("process brief", "err", err)
			writeErr(w, http.StatusInternalServerError, "internal error")
		}
	})
	mux.HandleFunc("GET /briefs/{id}", func(w http.ResponseWriter, r *http.Request) {
		rec, ok := svc.Get(r.PathValue("id"))
		if !ok {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		writeJSON(w, http.StatusOK, rec)
	})
	return mux
}

// readUpload accepts a multipart form with a "file" field, or a raw
// text/plain body.
func readUpload(w http.ResponseWriter, r *http.Request) (name, ctype string, data []byte, err error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch mt {
	case "multipart/form-data":
		f, hdr, err := r.FormFile("file")
		if err != nil {
			return "", "", nil, errors.New(`multipart body needs a "file" field`)
		}
		defer f.Close()
		data, err = io.ReadAll(f)
		if err != nil {
			return "", "", nil, err
		}
		ct := hdr.Header.Get("Content-Type")
		if ct == "" {
			ct = "text/plain"
		}
		return hdr.Filename, ct, data, nil
	case "text/plain":
		data, err = io.ReadAll(r.Body)
		if err != nil {
			return "", "", nil, err
		}
		return "brief.txt", "text/plain", data, nil
	default:
		return "", "", nil, errors.New("send text/plain or multipart/form-data")
	}
}

func isUpstream(err error) bool {
	var se *gemini.StatusError
	return errors.As(err, &se)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
