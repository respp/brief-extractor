// Package redact replaces personal data in a brief with placeholders before
// the text leaves the service. The model only ever sees the placeholders.
package redact

import (
	"fmt"
	"regexp"
	"sort"
)

// Kind is the type of personal data a rule matches.
type Kind string

const (
	Email Kind = "EMAIL"
	Phone Kind = "PHONE"
	RUT   Kind = "RUT" // Chilean national ID, e.g. 12.345.678-5
	Card  Kind = "CARD"
)

type rule struct {
	kind Kind
	re   *regexp.Regexp
	// skip, if set, rejects a match that the regexp alone can't tell apart.
	skip func(string) bool
}

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// notAPhone keeps ISO dates (2024-09-01 has 8 digits too) and short numbers.
func notAPhone(m string) bool {
	digits := 0
	for _, c := range m {
		if c >= '0' && c <= '9' {
			digits++
		}
	}
	return digits < 8 || isoDate.MatchString(m)
}

// Order matters: RUT and card numbers look like phone numbers, so they go first.
var rules = []rule{
	{Email, regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`), nil},
	{RUT, regexp.MustCompile(`\b\d{1,2}\.?\d{3}\.?\d{3}-[\dkK]\b`), nil},
	{Card, regexp.MustCompile(`\b(?:\d{4}[ -]?){3}\d{4}\b`), nil},
	{Phone, regexp.MustCompile(`\+?\d[\d ()\-]{7,}\d`), notAPhone},
}

// Result holds the redacted text and how many values of each kind were
// replaced. The original values are not kept: nothing downstream needs them.
type Result struct {
	Text   string
	Counts map[Kind]int
}

// Text replaces every match with a numbered placeholder like [EMAIL_1].
// The same value gets the same placeholder, so the model can still tell
// that two mentions are the same person.
func Text(in string) Result {
	counts := map[Kind]int{}
	out := in
	for _, r := range rules {
		seen := map[string]string{}
		out = r.re.ReplaceAllStringFunc(out, func(m string) string {
			if r.skip != nil && r.skip(m) {
				return m
			}
			if p, ok := seen[m]; ok {
				return p
			}
			counts[r.kind]++
			p := fmt.Sprintf("[%s_%d]", r.kind, counts[r.kind])
			seen[m] = p
			return p
		})
	}
	return Result{Text: out, Counts: counts}
}

// Total is the number of distinct values replaced.
func (r Result) Total() int {
	n := 0
	for _, c := range r.Counts {
		n += c
	}
	return n
}

// Summary returns the counts in a stable order, for logs.
func (r Result) Summary() string {
	kinds := make([]string, 0, len(r.Counts))
	for k := range r.Counts {
		kinds = append(kinds, string(k))
	}
	sort.Strings(kinds)
	s := ""
	for i, k := range kinds {
		if i > 0 {
			s += " "
		}
		s += fmt.Sprintf("%s=%d", k, r.Counts[Kind(k)])
	}
	return s
}

var placeholder = regexp.MustCompile(`\[(EMAIL|PHONE|RUT|CARD)_\d+\]`)

// HasPlaceholder reports whether s contains a token produced by Text.
func HasPlaceholder(s string) bool { return placeholder.MatchString(s) }
