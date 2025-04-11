package brief

import (
	"strings"
	"testing"
)

func valid() Brief {
	return Brief{Client: "Acme", Campaign: "Launch", StartDate: "2024-09-01", EndDate: "2024-09-30",
		Budget: Budget{Amount: 100, Currency: "USD"}, Channels: []string{"search"}}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name string
		mod  func(*Brief)
		want string // substring of the error, "" = valid
	}{
		{"valid", func(*Brief) {}, ""},
		{"same day campaign", func(b *Brief) { b.EndDate = b.StartDate }, ""},
		{"impossible date", func(b *Brief) { b.StartDate = "2024-02-30" }, "start_date"},
		{"end before start", func(b *Brief) { b.EndDate = "2024-08-31" }, "before"},
		{"negative budget", func(b *Brief) { b.Budget.Amount = -5 }, "budget.amount"},
		{"currency name instead of code", func(b *Brief) { b.Budget.Currency = "dollars" }, "ISO 4217"},
		{"no channels", func(b *Brief) { b.Channels = nil }, "channels"},
		{"blank client", func(b *Brief) { b.Client = "  " }, "client"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := valid()
			tt.mod(&b)
			err := b.Validate()
			if tt.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestValidateReportsAllProblems(t *testing.T) {
	err := Brief{}.Validate()
	for _, f := range []string{"client", "campaign", "start_date", "end_date", "budget.amount", "currency", "channels"} {
		if !strings.Contains(err.Error(), f) {
			t.Errorf("error does not mention %s: %v", f, err)
		}
	}
}
