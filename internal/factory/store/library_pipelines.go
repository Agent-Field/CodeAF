package store

import (
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
)

// pipelineChange is one library pipeline's last change as the file keeps it:
// its print ([pipeline.LibraryPrints]), to tell whether a later write changed
// it, and who changed it and when, empty when not known (a pipeline unchanged
// since a library written before this was kept).
type pipelineChange struct {
	Print string `json:"print"`
	factory.RulesChange
}

// pipelineChanges are the per-pipeline changes after slot's library is
// replaced by text, written by: a pipeline whose print moved, or that is new,
// is by's; one whose print did not keeps its own; one text drops is gone.
func pipelineChanges(slot librarySlot, text string, by factory.RulesChange) map[string]pipelineChange {
	prints := pipeline.LibraryPrints(text)
	if len(prints) == 0 {
		return nil
	}
	var before map[string]string
	if slot.Pipelines == nil && slot.Text != "" {
		// A library kept before its pipelines were: what is unchanged since
		// is known unchanged, by nobody known.
		before = pipeline.LibraryPrints(slot.Text)
	}
	out := make(map[string]pipelineChange, len(prints))
	for name, print := range prints {
		switch old, ok := slot.Pipelines[name]; {
		case ok && old.Print == print:
			out[name] = old
		case before[name] == print:
			out[name] = pipelineChange{Print: print}
		default:
			out[name] = pipelineChange{Print: print, RulesChange: by}
		}
	}
	return out
}

// changesOf is each pipeline's known last change, for the read.
func changesOf(slot librarySlot) map[string]factory.RulesChange {
	var out map[string]factory.RulesChange
	for name, c := range slot.Pipelines {
		if c.ChangedBy == "" && c.ChangedAt == nil {
			continue
		}
		if out == nil {
			out = map[string]factory.RulesChange{}
		}
		out[name] = c.RulesChange
	}
	return out
}
