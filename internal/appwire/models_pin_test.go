package appwire

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// pinSettler is the fake engine plus the Settings window's lists, recording the
// pins that reach it.
type pinSettler struct {
	*fakeEngine
	pinned []string
}

func (pinSettler) Rules() ([]Rule, error)                           { return nil, nil }
func (pinSettler) RemoveRule(string) error                          { return nil }
func (pinSettler) Memories(int) ([]Memory, error)                   { return nil, nil }
func (pinSettler) ForgetMemory(string) error                        { return nil }
func (pinSettler) ExportSpend(time.Time, time.Time) (string, error) { return "", nil }
func (p *pinSettler) PinModels(ids []string) (Settings, error) {
	p.pinned = ids
	return Settings{}, nil
}

func pinIDs(n int) string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("%q", fmt.Sprintf("vendor/model-%d", i+1))
	}
	return `{"ids":[` + strings.Join(ids, ",") + `]}`
}

// Design 2 CP2/CP3 (owner, 30 Nov): up to five pinned models, in menu order
// (⌥⌘1–5); a sixth is refused until one is unpinned.
func TestFiveModelsCanBePinnedInOrderAndASixthIsRefused(t *testing.T) {
	e := &pinSettler{fakeEngine: &fakeEngine{}}
	if _, err := methods["models.pin"].call(e, json.RawMessage(pinIDs(5))); err != nil {
		t.Fatalf("five pins refused: %v", err)
	}
	want := []string{"vendor/model-1", "vendor/model-2", "vendor/model-3", "vendor/model-4", "vendor/model-5"}
	if !slices.Equal(e.pinned, want) {
		t.Fatalf("pins reached the engine as %v, want %v in order", e.pinned, want)
	}
	e.pinned = nil
	if _, err := methods["models.pin"].call(e, json.RawMessage(pinIDs(6))); codeOf(err) != CodeBadParams {
		t.Fatalf("six pins = %v, want bad_params", err)
	}
	if e.pinned != nil {
		t.Fatalf("a refused sixth pin still reached the engine: %v", e.pinned)
	}
}
