// Package brief defines the structured data pulled out of a campaign brief.
package brief

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Brief is what the model has to return. Every field maps 1:1 to the JSON
// schema sent to Gemini (see Schema).
type Brief struct {
	Client    string   `json:"client"`
	Campaign  string   `json:"campaign"`
	StartDate string   `json:"start_date"` // YYYY-MM-DD
	EndDate   string   `json:"end_date"`   // YYYY-MM-DD
	Budget    Budget   `json:"budget"`
	Channels  []string `json:"channels"`
	Audience  string   `json:"audience"`
}

type Budget struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"` // ISO 4217, e.g. USD
}

const dateLayout = "2006-01-02"

// Validate checks the things a JSON schema can't: real dates, date order,
// a positive budget and a known currency code shape.
func (b Brief) Validate() error {
	var errs []error
	if strings.TrimSpace(b.Client) == "" {
		errs = append(errs, errors.New("client is empty"))
	}
	if strings.TrimSpace(b.Campaign) == "" {
		errs = append(errs, errors.New("campaign is empty"))
	}
	start, err := time.Parse(dateLayout, b.StartDate)
	if err != nil {
		errs = append(errs, fmt.Errorf("start_date %q is not YYYY-MM-DD", b.StartDate))
	}
	end, err2 := time.Parse(dateLayout, b.EndDate)
	if err2 != nil {
		errs = append(errs, fmt.Errorf("end_date %q is not YYYY-MM-DD", b.EndDate))
	}
	if err == nil && err2 == nil && end.Before(start) {
		errs = append(errs, fmt.Errorf("end_date %s is before start_date %s", b.EndDate, b.StartDate))
	}
	if b.Budget.Amount <= 0 {
		errs = append(errs, fmt.Errorf("budget.amount must be > 0, got %v", b.Budget.Amount))
	}
	if len(b.Budget.Currency) != 3 || strings.ToUpper(b.Budget.Currency) != b.Budget.Currency {
		errs = append(errs, fmt.Errorf("budget.currency %q is not an ISO 4217 code", b.Budget.Currency))
	}
	if len(b.Channels) == 0 {
		errs = append(errs, errors.New("channels is empty"))
	}
	return errors.Join(errs...)
}

// Schema is the OpenAPI-style schema Gemini accepts in
// generationConfig.responseSchema.
func Schema() map[string]any {
	str := map[string]any{"type": "STRING"}
	return map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"client":     str,
			"campaign":   str,
			"start_date": map[string]any{"type": "STRING", "description": "YYYY-MM-DD"},
			"end_date":   map[string]any{"type": "STRING", "description": "YYYY-MM-DD"},
			"budget": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"amount":   map[string]any{"type": "NUMBER"},
					"currency": map[string]any{"type": "STRING", "description": "ISO 4217"},
				},
				"required": []string{"amount", "currency"},
			},
			"channels": map[string]any{"type": "ARRAY", "items": str},
			"audience": str,
		},
		"required": []string{"client", "campaign", "start_date", "end_date", "budget", "channels"},
	}
}
