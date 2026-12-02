package executor

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/stated"
)

// A STORE FENCE IS FAIL-CLOSED (integrator review of live8). The person's own
// widening could still take parts of it down: `off` built no fence at all,
// `docker` left the container service (which can mount the store) open, and a
// folder at, above or inside the store skipped or reopened it. A fence that
// closes a store now refuses each, with a stated reason, instead of building
// a weaker fence. A widening that does not reach the store is still kept.
func TestAStoreFenceRefusesSettingsThatWouldWeakenIt(t *testing.T) {
	base := t.TempDir()
	store := filepath.Join(base, "factory")
	root := filepath.Join(store, "work", "7")
	other := filepath.Join(base, "elsewhere")
	for _, dir := range []string{root, filepath.Join(store, "records"), other} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	build := func(allow FenceAllow) (*Fence, error) {
		return NewFence(FenceOptions{Root: root, Home: base, StateDir: filepath.Join(base, "state"), Allow: allow,
			Closed: []ClosedFolder{{Dir: store, Open: []string{"work"}}}})
	}
	for name, allow := range map[string]FenceAllow{
		"off":                       {Off: true},
		"docker":                    {Docker: true},
		"the store itself":          {Paths: []string{store}},
		"a folder inside the store": {Paths: []string{filepath.Join(store, "records")}},
		"a folder above the store":  {Paths: []string{base}},
	} {
		f, err := build(allow)
		words, said := stated.Words(err)
		if err == nil || !said || words == "" || !errors.Is(err, ErrFenceRequired) || f != nil {
			t.Errorf("%s: built a fence %v (%v); want a stated refusal", name, f != nil, err)
		}
	}
	f, err := build(FenceAllow{Paths: []string{other}})
	if err != nil || f == nil || !f.Allows(filepath.Join(other, "x"), true) || f.Allows(filepath.Join(store, "records", "r"), false) {
		t.Fatalf("a widening away from the store: fence %v, %v", f != nil, err)
	}
}
