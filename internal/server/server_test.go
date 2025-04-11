package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/respp/brief-extractor/internal/brief"
	"github.com/respp/brief-extractor/internal/extract"
	"github.com/respp/brief-extractor/internal/gemini"
)

type memFiles struct{}

func (memFiles) Put(context.Context, string, string, []byte) (string, error) { return "f1", nil }

// fakeGemini is an httptest server that speaks the generateContent shape and
// answers with the given JSON text (or status code).
func fakeGemini(t *testing.T, status int, answer string, seen *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*seen = append(*seen, string(b))
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		text, _ := json.Marshal(answer)
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":`+string(text)+`}]},"finishReason":"STOP"}]}`)
	}))
}

func newHandler(url string) http.Handler {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := &gemini.Client{BaseURL: url, APIKey: "k", Model: "gemini-1.5-flash", Schema: brief.Schema()}
	return New(&extract.Service{Model: m, Files: memFiles{}, Log: log, MaxAttempts: 2}, log)
}

const good = `{"client":"Acme","campaign":"Launch","start_date":"2024-09-01","end_date":"2024-09-30","budget":{"amount":500,"currency":"CLP"},"channels":["display"],"audience":""}`

func TestPostAndGetBrief(t *testing.T) {
	var seen []string
	g := fakeGemini(t, 200, good, &seen)
	defer g.Close()
	h := newHandler(g.URL)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "brief.txt")
	_, _ = io.WriteString(fw, "Acme launch, contact pedro@acme.cl, 500 CLP in display, all of September 2024")
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/briefs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", rr.Code, rr.Body)
	}
	var rec extract.Record
	if err := json.Unmarshal(rr.Body.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Brief.Client != "Acme" || rec.Redacted["EMAIL"] != 1 {
		t.Errorf("record = %+v", rec)
	}
	if strings.Contains(seen[0], "pedro@acme.cl") {
		t.Error("email reached the model request")
	}
	if !strings.Contains(seen[0], `"responseSchema"`) {
		t.Error("request to the model has no responseSchema")
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/briefs/"+rec.ID, nil))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"campaign":"Launch"`) {
		t.Errorf("GET = %d %s", rr.Code, rr.Body)
	}
}

func TestPostErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		answer string
		ctype  string
		want   int
	}{
		{"invalid output twice", 200, `{"client":"Acme"}`, "text/plain", http.StatusUnprocessableEntity},
		{"model down", 503, "", "text/plain", http.StatusBadGateway},
		{"bad content type", 200, good, "application/pdf", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seen []string
			g := fakeGemini(t, tt.status, tt.answer, &seen)
			defer g.Close()
			req := httptest.NewRequest(http.MethodPost, "/briefs", strings.NewReader("brief"))
			req.Header.Set("Content-Type", tt.ctype)
			rr := httptest.NewRecorder()
			newHandler(g.URL).ServeHTTP(rr, req)
			if rr.Code != tt.want {
				t.Errorf("status = %d, want %d (%s)", rr.Code, tt.want, rr.Body)
			}
		})
	}
}

func TestGetUnknown(t *testing.T) {
	rr := httptest.NewRecorder()
	newHandler("http://unused").ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/briefs/br_99", nil))
	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d", rr.Code)
	}
}
