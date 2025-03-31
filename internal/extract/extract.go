// Package extract runs the pipeline: keep the original file, redact personal
// data, ask the model for structured output, check it, retry with the error.
package extract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/respp/brief-extractor/internal/brief"
	"github.com/respp/brief-extractor/internal/gemini"
	"github.com/respp/brief-extractor/internal/redact"
)

// Model returns the raw JSON text for a prompt. *gemini.Client is one.
type Model interface {
	Generate(ctx context.Context, prompt string) (string, error)
}

// Attachments keeps the original file. *drive.Client and drive.Dir are two.
type Attachments interface {
	Put(ctx context.Context, name, mimeType string, data []byte) (string, error)
}

// Record is what the service stores and returns for one brief.
type Record struct {
	ID        string              `json:"id"`
	FileID    string              `json:"file_id"`
	Brief     brief.Brief         `json:"brief"`
	Redacted  map[redact.Kind]int `json:"redacted"`
	Attempts  int                 `json:"attempts"`
	CreatedAt time.Time           `json:"created_at"`
}

// ErrInvalidOutput means the model never returned a brief that passed checks.
var ErrInvalidOutput = errors.New("model output did not pass validation")

type Service struct {
	Model       Model
	Files       Attachments
	MaxAttempts int // default 3
	Log         *slog.Logger

	mu   sync.Mutex
	seq  int
	byID map[string]Record
}

const instructions = `Extract the campaign brief below into the JSON schema you were given.
Dates must be YYYY-MM-DD. Currency must be an ISO 4217 code.
Values like [EMAIL_1] or [PHONE_2] are redacted personal data: never copy them into any field.
Brief:
`

func (s *Service) Process(ctx context.Context, name, mimeType string, data []byte) (Record, error) {
	log := s.Log
	if log == nil {
		log = slog.Default()
	}
	max := s.MaxAttempts
	if max <= 0 {
		max = 3
	}

	fileID, err := s.Files.Put(ctx, name, mimeType, data)
	if err != nil {
		return Record{}, fmt.Errorf("store original: %w", err)
	}

	red := redact.Text(string(data))
	log.Info("redacted brief", "file_id", fileID, "redactions", red.Summary())

	prompt := instructions + red.Text
	var lastErr error
	for attempt := 1; attempt <= max; attempt++ {
		raw, err := s.Model.Generate(ctx, prompt)
		if err != nil {
			var se *gemini.StatusError
			if errors.As(err, &se) && se.Retryable() && attempt < max {
				lastErr = err
				log.Warn("model call failed, retrying", "attempt", attempt, "err", err)
				if err := sleep(ctx, time.Duration(attempt)*200*time.Millisecond); err != nil {
					return Record{}, err
				}
				continue
			}
			return Record{}, fmt.Errorf("model: %w", err)
		}

		b, err := decode(raw)
		if err == nil {
			err = b.Validate()
		}
		if err == nil {
			err = noPlaceholders(b)
		}
		if err == nil {
			return s.save(Record{FileID: fileID, Brief: b, Redacted: red.Counts, Attempts: attempt}), nil
		}

		lastErr = err
		log.Warn("invalid model output", "attempt", attempt, "err", err)
		// Same redacted text, plus what was wrong. The model fixes most
		// date-format and currency mistakes on the second try.
		prompt = instructions + red.Text + "\n\nYour previous answer was rejected: " + err.Error() + "\nReturn the corrected JSON only."
	}
	return Record{}, fmt.Errorf("%w after %d attempts: %v", ErrInvalidOutput, max, lastErr)
}

func decode(raw string) (brief.Brief, error) {
	var b brief.Brief
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return b, fmt.Errorf("not the expected JSON: %w", err)
	}
	return b, nil
}

// noPlaceholders rejects answers that copied a redaction token into a field.
func noPlaceholders(b brief.Brief) error {
	fields := append([]string{b.Client, b.Campaign, b.Audience}, b.Channels...)
	for _, f := range fields {
		if redact.HasPlaceholder(f) {
			return fmt.Errorf("field %q contains a redacted placeholder", f)
		}
	}
	return nil
}

func (s *Service) save(r Record) Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID == nil {
		s.byID = map[string]Record{}
	}
	s.seq++
	r.ID = fmt.Sprintf("br_%d", s.seq)
	r.CreatedAt = time.Now().UTC()
	s.byID[r.ID] = r
	return r
}

func (s *Service) Get(id string) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byID[id]
	return r, ok
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
