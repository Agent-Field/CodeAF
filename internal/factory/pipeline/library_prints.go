package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// LibraryPrints is a fingerprint of each pipeline a library's text names, by
// name: its step list and every step as it resolves, so a change to a step a
// pipeline uses changes that pipeline's print and no other's. A text that
// does not read has none.
func LibraryPrints(text string) map[string]string {
	lib, err := ParseLibrary(text)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, res := range WithLibrary(File{}, lib).Pipelines() {
		if res.From != FromLibrary {
			continue
		}
		raw, err := json.Marshal(struct {
			Steps  []string
			Stages []factory.Stage
		}{res.Steps, res.Stages})
		if err != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		out[res.Name] = hex.EncodeToString(sum[:])
	}
	return out
}
