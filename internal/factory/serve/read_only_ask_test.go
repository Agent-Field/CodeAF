package serve_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

// AN ASK THAT SAYS TO CHANGE NOTHING IS NOT STARTED INTO A WRITE STEP (live
// round 6). No pipeline here lets a run end with no change, and the write
// step must make one, so the door holds such a job for its person as a start
// rule would: start it anyway, change its pipeline, or drop it. It is not
// started, even when it was made to start at once.
func TestAReadOnlyAskIsHeldForItsPersonBeforeAWriteStep(t *testing.T) {
	for _, body := range []api.NewJob{
		{Repo: "acme/api", Title: "Explain how the cache expires entries", Text: "Read only: make no changes.", Source: "app", Autostart: true},
		{Repo: "acme/api", Title: "Audit the retry paths without changing any code", Source: "app", Start: "now"},
	} {
		t.Run(body.Title, func(t *testing.T) {
			f := newV2Jobs(t)
			f.h.Close()
			f.seam = factory.LocalSeam(f.st, time.Now())
			var launched []int
			f.seam.Launch = func(id int) error { launched = append(launched, id); return nil }
			f.h = serve.New(f.seam, f.cfg)
			raw, _ := json.Marshal(body)
			w := verbRequest(f.h, "POST", "/v1/jobs", string(raw))
			checkJSON(t, w, 201)
			var made struct {
				ID int `json:"id"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &made); err != nil {
				t.Fatal(err)
			}
			saved, err := f.st.Get(made.ID)
			if err != nil {
				t.Fatal(err)
			}
			if saved.State != factory.StateNeedsYou || saved.QKind != factory.QKindAskFirst || saved.Stream != nil {
				t.Fatalf("state %s/%s, stream %v; want held for its person before any step", saved.State, saved.QKind, saved.Stream)
			}
			if len(launched) != 0 {
				t.Fatalf("a held job was launched: %v", launched)
			}
			if !strings.Contains(saved.AskedFirstReason, "change nothing") || !strings.Contains(saved.AskedFirstReason, "write") {
				t.Fatalf("the hold says %q; want why: the ask says to change nothing and the write step must change something", saved.AskedFirstReason)
			}
		})
	}
}

// An ask that says what to change starts as it always did.
func TestAnAskThatSaysWhatToChangeIsNotHeld(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	f.seam = factory.LocalSeam(f.st, time.Now())
	f.h = serve.New(f.seam, f.cfg)
	raw, _ := json.Marshal(api.NewJob{Repo: "acme/api", Title: "Fix the cache expiry; don't change the public API", Source: "app"})
	w := verbRequest(f.h, "POST", "/v1/jobs", string(raw))
	checkJSON(t, w, 201)
	var made struct {
		ID int `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &made)
	saved, err := f.st.Get(made.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.QKind == factory.QKindAskFirst {
		t.Fatalf("an ask that names a change was held: %q", saved.AskedFirstReason)
	}
}
