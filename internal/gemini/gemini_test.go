package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGenerateSendsSchemaAndKeyInHeader(t *testing.T) {
	var got request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-1.5-flash:generateContent" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("key") != "" {
			t.Error("API key must not go in the query string")
		}
		if r.Header.Get("x-goog-api-key") != "test-key" {
			t.Errorf("x-goog-api-key = %q", r.Header.Get("x-goog-api-key"))
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"{\"client\":"},{"text":"\"Acme\"}"}]},"finishReason":"STOP"}]}`)
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, APIKey: "test-key", Model: "gemini-1.5-flash",
		Schema: map[string]any{"type": "OBJECT"}, System: "extract"}
	out, err := c.Generate(context.Background(), "brief text")
	if err != nil {
		t.Fatal(err)
	}
	if out != `{"client":"Acme"}` {
		t.Errorf("out = %s", out)
	}
	if got.GenerationConfig.ResponseMimeType != "application/json" {
		t.Errorf("responseMimeType = %q", got.GenerationConfig.ResponseMimeType)
	}
	if got.GenerationConfig.ResponseSchema["type"] != "OBJECT" {
		t.Errorf("responseSchema not sent: %v", got.GenerationConfig.ResponseSchema)
	}
	if got.SystemInstruction == nil || got.SystemInstruction.Parts[0].Text != "extract" {
		t.Errorf("systemInstruction = %+v", got.SystemInstruction)
	}
	if got.Contents[0].Parts[0].Text != "brief text" {
		t.Errorf("contents = %+v", got.Contents)
	}
}

func TestGenerateErrors(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		blocked   bool
		retryable bool
	}{
		{"rate limited", 429, `{"error":{"message":"quota"}}`, false, true},
		{"server error", 503, `unavailable`, false, true},
		{"bad request", 400, `{"error":{"message":"bad schema"}}`, false, false},
		{"prompt blocked", 200, `{"promptFeedback":{"blockReason":"SAFETY"}}`, true, false},
		{"answer stopped for safety", 200, `{"candidates":[{"content":{"parts":[{"text":"x"}]},"finishReason":"SAFETY"}]}`, true, false},
		{"no candidates", 200, `{"candidates":[]}`, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer srv.Close()
			c := &Client{BaseURL: srv.URL, Model: "m"}
			_, err := c.Generate(context.Background(), "x")
			if err == nil {
				t.Fatal("want error")
			}
			if errors.Is(err, ErrBlocked) != tt.blocked {
				t.Errorf("blocked = %v, want %v (%v)", !tt.blocked, tt.blocked, err)
			}
			var se *StatusError
			if errors.As(err, &se) && se.Retryable() != tt.retryable {
				t.Errorf("retryable = %v, want %v", se.Retryable(), tt.retryable)
			}
			if tt.retryable && !errors.As(err, &se) {
				t.Errorf("want *StatusError, got %T", err)
			}
		})
	}
}
