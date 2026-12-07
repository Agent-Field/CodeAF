package serve_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

func TestPhoneOrgFeedReportsVisibleNeedsAndRemoval(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	it, err := st.Create(factory.Item{Title: "Review this", Repo: "owner/repo", State: factory.StateNeedsYou, Question: "Which file?", QKind: "step", Changed: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	h := serve.New(factory.Seam{
		Load:   func() (factory.Snapshot, error) { items, err := st.List(); return factory.Snapshot{Items: items}, err },
		GitHub: func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: "mei"}, nil },
	}, config)
	t.Cleanup(h.Close)
	read := func(path string) phonefeed.Page {
		t.Helper()
		w := verbRequest(h, http.MethodGet, path, "")
		var page phonefeed.Page
		if err := json.Unmarshal(w.Body.Bytes(), &page); w.Code != 200 || err != nil {
			t.Fatalf("%d %s %v", w.Code, w.Body, err)
		}
		return page
	}
	before := read("/v1/phone/needs?limit=1")
	if len(before.Rows) != 1 || before.Rows[0].ID != fmt.Sprintf("job:%d:decision", it.ID) || before.Counts["waiting"] != 1 {
		t.Fatalf("%+v", before)
	}
	if err := st.Update(it.ID, func(i *factory.Item) error { i.State = factory.StateShipped; i.Question = ""; i.QKind = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	changes := read("/v1/phone/changes?cursor=" + before.Cursor)
	if len(changes.Events) != 2 || changes.Events[0].Kind != "finished" || changes.Events[1].Kind != "removed" {
		t.Fatalf("%+v", changes)
	}
}

func TestOrgPhoneEvidenceReturnsTypedFactoryProof(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.Create(factory.Item{
		Title: "Review this", Repo: "owner/repo", State: factory.StateNeedsYou, Question: "Which file?", QKind: "step",
		Proof:  []factory.Claim{{Text: "Decode works", OK: true, Medium: "test", Evidence: "go test"}, {Text: "Other platforms"}},
		Change: &factory.Change{Files: []factory.ChangedFile{{Path: "reader.go"}}},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "test", Result: &factory.StageResult{
			Done: true, Tests: &factory.TestCounts{Passed: 5, Failed: 1},
		}}}},
		PullRequest: &factory.PullRequest{Number: 41, URL: "https://github.com/owner/repo/pull/41",
			CheckRuns: []factory.CheckRun{{Name: "build", State: "success", URL: "https://github.com/owner/repo/actions/runs/7"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config
	cfg.Store = st
	h := serve.New(factory.Seam{
		Load:   func() (factory.Snapshot, error) { items, err := st.List(); return factory.Snapshot{Items: items}, err },
		GitHub: func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: "mei"}, nil },
	}, cfg)
	t.Cleanup(h.Close)
	w := verbRequest(h, http.MethodGet, "/v1/phone/needs", "")
	var feed phonefeed.Page
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &feed) != nil || len(feed.Rows) != 1 {
		t.Fatalf("phone feed: %d %s", w.Code, w.Body)
	}
	row := feed.Rows[0]
	q := url.Values{"id": {row.ID}, "revision": {row.Revision}}
	w = verbRequest(h, http.MethodGet, "/v1/phone/evidence?"+q.Encode(), "")
	var evidence struct {
		Proof *struct {
			Claims []struct{ Proven bool }
			Tests  []struct{ Passed, Failed int }
			Files  []string
			PR     *struct {
				URL    string
				Checks []struct{ Name, URL string }
			}
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &evidence) != nil {
		t.Fatalf("phone evidence: %d %s", w.Code, w.Body)
	}
	proof := evidence.Proof
	if proof == nil || len(proof.Claims) != 2 || !proof.Claims[0].Proven || proof.Claims[1].Proven ||
		len(proof.Tests) != 1 || proof.Tests[0].Passed != 5 || proof.Tests[0].Failed != 1 ||
		len(proof.Files) != 1 || proof.Files[0] != "reader.go" || proof.PR == nil || proof.PR.URL == "" ||
		len(proof.PR.Checks) != 1 || proof.PR.Checks[0].Name != "build" {
		t.Fatalf("typed proof: %s", w.Body)
	}
}

func TestPhonePersonalPlanOffersDesktopActions(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	f.cfg.Mode = api.FactorySolo
	f.h = serve.New(f.seam, f.cfg)
	plan := manualAsk(factory.AutonomyManual)
	plan.Assignee = ""
	plan.Question = factory.ApproveQuestion("write")
	plan.Stages[1] = factory.Stage{Name: factory.ApproveName, Kind: factory.StageGate, On: true}
	plan.Stream.Phases[1] = factory.Phase{Name: factory.ApproveName, Kind: factory.StageGate, State: factory.PhaseWaiting}
	it := f.create(t, plan)
	job := f.read(t, it)
	if job.NeedsYou == nil || job.NeedsYou.Kind != factory.NeedsApprovePlan || !job.Can.Approve || !job.Can.RejectPlan || !job.Can.Answer {
		t.Fatalf("desktop plan decision = %+v, actions = %+v", job.NeedsYou, job.Can)
	}
	w := verbRequest(f.h, http.MethodGet, "/v1/phone/needs", "")
	var page phonefeed.Page
	if err := json.Unmarshal(w.Body.Bytes(), &page); w.Code != 200 || err != nil {
		t.Fatalf("phone needs: %d %s (%v)", w.Code, w.Body, err)
	}
	for _, row := range page.Rows {
		if row.ID != fmt.Sprintf("job:%d:decision", it.ID) {
			continue
		}
		if len(row.ActionBlocks) != 0 {
			t.Errorf("signed-in approval has blocks: %v", row.ActionBlocks)
		}
		for _, action := range []string{"approve", "reject_plan", "answer"} {
			if !slices.Contains(row.Actions, action) {
				t.Errorf("plan actions = %v, missing %q", row.Actions, action)
			}
		}
		return
	}
	t.Fatal("phone feed omitted the plan decision")
}

func TestPhonePersonalPlanExplainsWhyApprovalIsDisabled(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	f.person = ""
	f.cfg.Mode = api.FactorySolo
	f.h = serve.New(f.seam, f.cfg)
	plan := manualAsk(factory.AutonomyManual)
	plan.Assignee = ""
	plan.Question = factory.ApproveQuestion("write")
	plan.Stages[1] = factory.Stage{Name: factory.ApproveName, Kind: factory.StageGate, On: true}
	plan.Stream.Phases[1] = factory.Phase{Name: factory.ApproveName, Kind: factory.StageGate, State: factory.PhaseWaiting}
	it := f.create(t, plan)
	job := f.read(t, it)
	if job.Can.Approve || !job.Can.Answer || !job.Can.RejectPlan {
		t.Fatalf("desktop plan actions: %+v", job.Can)
	}
	f.post(t, it, "approve", "{}", 422)
	w := verbRequest(f.h, http.MethodGet, "/v1/phone/needs", "")
	var page struct {
		Rows []struct {
			ID           string
			Actions      []string
			ActionBlocks map[string]string `json:"action_blocks"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); w.Code != 200 || err != nil || len(page.Rows) != 1 {
		t.Fatalf("phone needs: %d %s (%v)", w.Code, w.Body, err)
	}
	row := page.Rows[0]
	if row.ID != fmt.Sprintf("job:%d:decision", it.ID) || row.ActionBlocks["approve"] != "requires_github" ||
		slices.Contains(row.Actions, "approve") || !slices.Contains(row.Actions, "answer") || !slices.Contains(row.Actions, "reject_plan") {
		t.Fatalf("phone decision: %+v", row)
	}
}
