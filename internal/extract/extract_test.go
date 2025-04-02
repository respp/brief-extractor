package extract

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/respp/brief-extractor/internal/gemini"
)

// fakeModel returns canned answers in order and records every prompt.
type fakeModel struct {
	answers []string
	errs    []error
	prompts []string
}

func (f *fakeModel) Generate(_ context.Context, prompt string) (string, error) {
	i := len(f.prompts)
	f.prompts = append(f.prompts, prompt)
	if i < len(f.errs) && f.errs[i] != nil {
		return "", f.errs[i]
	}
	return f.answers[i], nil
}

type memFiles struct{ got [][]byte }

func (m *memFiles) Put(_ context.Context, _, _ string, data []byte) (string, error) {
	m.got = append(m.got, data)
	return "file-1", nil
}

const good = `{"client":"Acme Foods","campaign":"Spring launch","start_date":"2024-09-01","end_date":"2024-10-15","budget":{"amount":25000,"currency":"USD"},"channels":["search","youtube"],"audience":"parents 25-40"}`

const briefText = `Client: Acme Foods. Campaign: Spring launch.
Owner: Maria Soto, maria.soto@acme.com, +56 9 8765 4321, RUT 15.432.876-1.
Runs 2024-09-01 to 2024-10-15, USD 25,000 on search and YouTube.`

func newService(m Model, f Attachments) *Service {
	return &Service{Model: m, Files: f, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestProcessNeverSendsPersonalData(t *testing.T) {
	m := &fakeModel{answers: []string{good}}
	files := &memFiles{}
	rec, err := newService(m, files).Process(context.Background(), "b.txt", "text/plain", []byte(briefText))
	if err != nil {
		t.Fatal(err)
	}
	for _, pii := range []string{"maria.soto@acme.com", "+56 9 8765 4321", "15.432.876-1"} {
		if strings.Contains(m.prompts[0], pii) {
			t.Errorf("prompt contains %q", pii)
		}
	}
	// The original, unredacted, is what goes to Drive.
	if string(files.got[0]) != briefText {
		t.Error("original file was not stored as-is")
	}
	if rec.Redacted["EMAIL"] != 1 || rec.Redacted["PHONE"] != 1 || rec.Redacted["RUT"] != 1 {
		t.Errorf("redacted = %v", rec.Redacted)
	}
	if rec.Brief.Client != "Acme Foods" || rec.Attempts != 1 || rec.FileID != "file-1" {
		t.Errorf("record = %+v", rec)
	}
}

func TestProcessRetriesWithTheValidationError(t *testing.T) {
	bad := strings.Replace(good, `"2024-10-15"`, `"15/10/2024"`, 1)
	m := &fakeModel{answers: []string{bad, good}}
	rec, err := newService(m, &memFiles{}).Process(context.Background(), "b.txt", "text/plain", []byte(briefText))
	if err != nil {
		t.Fatal(err)
	}
	if rec.Attempts != 2 {
		t.Errorf("attempts = %d, want 2", rec.Attempts)
	}
	if !strings.Contains(m.prompts[1], `end_date "15/10/2024" is not YYYY-MM-DD`) {
		t.Errorf("second prompt does not carry the error:\n%s", m.prompts[1])
	}
}

func TestProcessRejectsBadOutput(t *testing.T) {
	cases := map[string]string{
		"not json":           `Sure! Here is the brief: ...`,
		"unknown field":      strings.Replace(good, `"audience"`, `"owner_email":"x","audience"`, 1),
		"copied a token":     strings.Replace(good, `"Acme Foods"`, `"[EMAIL_1]"`, 1),
		"end before start":   strings.Replace(good, `"2024-10-15"`, `"2024-08-01"`, 1),
		"zero budget":        strings.Replace(good, `25000`, `0`, 1),
		"lowercase currency": strings.Replace(good, `"USD"`, `"usd"`, 1),
	}
	for name, ans := range cases {
		t.Run(name, func(t *testing.T) {
			m := &fakeModel{answers: []string{ans, ans, ans}}
			_, err := newService(m, &memFiles{}).Process(context.Background(), "b.txt", "text/plain", []byte(briefText))
			if !errors.Is(err, ErrInvalidOutput) {
				t.Fatalf("err = %v, want ErrInvalidOutput", err)
			}
			if len(m.prompts) != 3 {
				t.Errorf("calls = %d, want 3", len(m.prompts))
			}
		})
	}
}

func TestProcessRetriesRateLimitButNotBlocked(t *testing.T) {
	m := &fakeModel{
		answers: []string{"", good},
		errs:    []error{&gemini.StatusError{Code: 429}},
	}
	rec, err := newService(m, &memFiles{}).Process(context.Background(), "b.txt", "text/plain", []byte(briefText))
	if err != nil || rec.Attempts != 2 {
		t.Fatalf("rec = %+v, err = %v", rec, err)
	}

	m = &fakeModel{errs: []error{gemini.ErrBlocked}, answers: []string{""}}
	_, err = newService(m, &memFiles{}).Process(context.Background(), "b.txt", "text/plain", []byte(briefText))
	if !errors.Is(err, gemini.ErrBlocked) || len(m.prompts) != 1 {
		t.Fatalf("err = %v, calls = %d", err, len(m.prompts))
	}
}

func TestGet(t *testing.T) {
	s := newService(&fakeModel{answers: []string{good}}, &memFiles{})
	rec, err := s.Process(context.Background(), "b.txt", "text/plain", []byte(briefText))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Get(rec.ID); !ok || got.Brief.Campaign != "Spring launch" {
		t.Errorf("Get(%q) = %+v, %v", rec.ID, got, ok)
	}
	if _, ok := s.Get("nope"); ok {
		t.Error("Get(nope) found something")
	}
}
