package serve_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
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

// THE HOLD IS DECIDED FROM THE SELECTED PIPELINE (integrator review of live
// round 6). A pipeline with no write step can end with no change, so an ask to
// change nothing on it is not held: not when it is made, and not when it is a
// quoted Start now hand-off. And words that merely name a read-only thing ask
// for a change to it, so they are not held either.
func TestAReadOnlyHoldFollowsTheSelectedPipelineAndAnExplicitAsk(t *testing.T) {
	noWrite := func() (pipeline.File, error) {
		p := pipeline.Defaults()
		p.DefaultBudget = 4
		p.Pipeline[factory.Kind("investigate")] = []string{"plan", "review"}
		return p, nil
	}
	setup := func(t *testing.T) (*v2Jobs, *[]int) {
		f := newV2Jobs(t)
		desk, err := lease.Open(f.st, f.cfg.LeaseOptions)
		if err != nil {
			t.Fatal(err)
		}
		real := factory.LocalSeam(f.st, now, factory.WithRunner(lease.NewDoors(desk)))
		f.seam.New, f.seam.NewJob, f.seam.NewJobQueued = real.New, real.NewJob, real.NewJobQueued
		var launched []int
		f.seam.Launch = func(id int) error { launched = append(launched, id); return nil }
		f.cfg.Pipeline = func(context.Context, string, string) (pipeline.File, error) { return noWrite() }
		f.seam.RecipeAt = func(string) (factory.Recipe, []factory.Problem, string, error) {
			p, err := noWrite()
			return p.Recipe(), nil, "", err
		}
		reopenJobs(t, f)
		return f, &launched
	}
	send := func(t *testing.T, f *v2Jobs, path, client string, body api.NewJob, want int, out any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, "http://localhost"+path, strings.NewReader(string(raw)))
		r.RemoteAddr = "127.0.0.1:60000"
		if client != "" {
			r.Header.Set(api.JobCreateClientIDHeader, client)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		checkJSON(t, w, want)
		if out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("body = %s", w.Body)
		}
	}
	notHeld := func(t *testing.T, f *v2Jobs, id int) factory.Item {
		t.Helper()
		saved, err := f.st.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if factory.ReadOnlyHeld(saved) || saved.QKind == factory.QKindAskFirst {
			t.Fatalf("job %d was held: %q (stages %v)", id, saved.AskedFirstReason, saved.Stages)
		}
		return saved
	}

	t.Run("a pipeline with no write step", func(t *testing.T) {
		f, launched := setup(t)
		var made api.JobCreated
		send(t, f, "/v1/jobs", "", api.NewJob{Repo: "acme/api", Title: "Explain how the cache expires entries", Text: "Read only: make no changes.", Pipeline: "investigate", Source: "app", Autostart: true}, http.StatusCreated, &made)
		notHeld(t, f, made.ID)
		if len(*launched) != 1 {
			t.Fatalf("launched %v; want the job started", *launched)
		}
	})
	t.Run("typed words on a pipeline with no write step", func(t *testing.T) {
		f, launched := setup(t)
		var made api.JobCreated
		send(t, f, "/v1/jobs", "", api.NewJob{Repo: "acme/api", Title: "Explain how the cache expires entries. Read only: make no changes.", Pipeline: "investigate", Autostart: true}, http.StatusCreated, &made)
		notHeld(t, f, made.ID)
		if len(*launched) != 1 {
			t.Fatalf("launched %v; want the job started", *launched)
		}
	})
	t.Run("a quoted Start now hand-off with no write step", func(t *testing.T) {
		f, _ := setup(t)
		assignee := "sam"
		body := api.NewJob{Repo: "acme/api", Title: "Investigate the leak", Text: "Read only: make no changes.", Pipeline: "investigate",
			Source: "hand-off", FromRef: &factory.SourceRef{Kind: "agent", ID: "chat", Title: "Prior chat"}, Assignee: &assignee, Start: "now"}
		const client = "6713e10a-fb0b-443e-b9b1-2b3f15cb4c53"
		var q api.ChatHandoffQuote
		send(t, f, api.ChatHandoffQuotePath, client, body, http.StatusOK, &q)
		body.HandoffQuote = q.ID
		var made api.JobCreated
		send(t, f, "/v1/jobs", client, body, http.StatusCreated, &made)
		if saved := notHeld(t, f, made.ID); saved.State != factory.StateQueued {
			t.Fatalf("the quoted hand-off is %s; want queued", saved.State)
		}
	})
	t.Run("a quoted Start now hand-off with a write step is held, not refused", func(t *testing.T) {
		f, _ := setup(t)
		assignee := "sam"
		body := api.NewJob{Repo: "acme/api", Title: "Investigate the leak", Text: "Read only: make no changes.",
			Source: "hand-off", FromRef: &factory.SourceRef{Kind: "agent", ID: "chat", Title: "Prior chat"}, Assignee: &assignee, Start: "now"}
		const client = "1db2bf2a-c137-4c1e-b82f-d61eef2a9d03"
		var q api.ChatHandoffQuote
		send(t, f, api.ChatHandoffQuotePath, client, body, http.StatusOK, &q)
		body.HandoffQuote = q.ID
		var made api.JobCreated
		send(t, f, "/v1/jobs", client, body, http.StatusCreated, &made)
		if saved, err := f.st.Get(made.ID); err != nil || !factory.ReadOnlyHeld(saved) || saved.Stream != nil {
			t.Fatalf("the quoted hand-off is %s/%s (%v); want held for its person", saved.State, saved.QKind, err)
		}
	})
	for _, title := range []string{
		"Fix the read-only flag on the config page",
		"Make the cache read-only",
		"Add a read-only mode for viewers",
		`Rename the "read only" badge to "view only"`,
	} {
		t.Run(title, func(t *testing.T) {
			f, _ := setup(t)
			var made api.JobCreated
			send(t, f, "/v1/jobs", "", api.NewJob{Repo: "acme/api", Title: title, Source: "app"}, http.StatusCreated, &made)
			notHeld(t, f, made.ID)
		})
	}
}
