package redact

import (
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		want   string
		counts map[Kind]int
	}{
		{
			name:   "email",
			in:     "Contact: ana.perez@acme.cl for approvals",
			want:   "Contact: [EMAIL_1] for approvals",
			counts: map[Kind]int{Email: 1},
		},
		{
			name:   "same email twice gets the same placeholder",
			in:     "ana@acme.cl, cc ana@acme.cl and bob@acme.cl",
			want:   "[EMAIL_1], cc [EMAIL_1] and [EMAIL_2]",
			counts: map[Kind]int{Email: 2},
		},
		{
			name:   "chilean rut with and without dots",
			in:     "RUT 12.345.678-5 / 9876543-K",
			want:   "RUT [RUT_1] / [RUT_2]",
			counts: map[Kind]int{RUT: 2},
		},
		{
			name:   "phone",
			in:     "Call +56 9 1234 5678 before Friday",
			want:   "Call [PHONE_1] before Friday",
			counts: map[Kind]int{Phone: 1},
		},
		{
			name:   "card is not mistaken for a phone",
			in:     "billed to 4111 1111 1111 1111",
			want:   "billed to [CARD_1]",
			counts: map[Kind]int{Card: 1},
		},
		{
			name:   "dates, budgets and years are left alone",
			in:     "From 2024-09-01 to 2024-10-15, budget USD 25,000, target 2025",
			want:   "From 2024-09-01 to 2024-10-15, budget USD 25,000, target 2025",
			counts: map[Kind]int{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Text(tt.in)
			if got.Text != tt.want {
				t.Errorf("Text()\n got %q\nwant %q", got.Text, tt.want)
			}
			if len(got.Counts) != len(tt.counts) {
				t.Fatalf("counts = %v, want %v", got.Counts, tt.counts)
			}
			for k, v := range tt.counts {
				if got.Counts[k] != v {
					t.Errorf("counts[%s] = %d, want %d", k, got.Counts[k], v)
				}
			}
		})
	}
}

func TestTextLeavesNoOriginals(t *testing.T) {
	pii := []string{"maria@agency.com", "+56 2 2345 6789", "15.432.876-1"}
	in := "Owner " + pii[0] + ", phone " + pii[1] + ", RUT " + pii[2]
	out := Text(in)
	for _, p := range pii {
		if strings.Contains(out.Text, p) {
			t.Errorf("redacted text still contains %q: %q", p, out.Text)
		}
	}
	if out.Total() != 3 {
		t.Errorf("Total() = %d, want 3 (%s)", out.Total(), out.Summary())
	}
}
