package store

import (
	"slices"
	"time"
)

// MaxSourceRefused is how many refused entries [SourceMeta.Refused] keeps.
const MaxSourceRefused = 20

// SourceRefusal is one entry a feed handed over that the factory refused
// before it became a job: its id at the source, its title as far as it could
// be read, why it was refused (redacted), and when.
type SourceRefusal struct {
	At    time.Time `json:"at"`
	ID    string    `json:"id,omitempty"`
	Title string    `json:"title,omitempty"`
	Why   string    `json:"why"`
}

// WithRefused puts the refusals of one pass in front of the earlier ones and
// keeps the newest [MaxSourceRefused]. A feed hands a refused entry over
// again on every pass, so an earlier line of the same entry refused for the
// same reason is dropped: the entry is listed once, at its latest refusal.
func WithRefused(kept []SourceRefusal, pass ...SourceRefusal) []SourceRefusal {
	if len(pass) == 0 {
		return kept
	}
	same := func(a, b SourceRefusal) bool { return a.ID == b.ID && a.Title == b.Title && a.Why == b.Why }
	out := append([]SourceRefusal{}, pass...)
	for _, k := range kept {
		if !slices.ContainsFunc(pass, func(p SourceRefusal) bool { return same(p, k) }) {
			out = append(out, k)
		}
	}
	if len(out) > MaxSourceRefused {
		out = out[:MaxSourceRefused]
	}
	return out
}
