package session

import (
	"path/filepath"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/plandb"
	"testing"
)

func TestTaskPartRerunCannotAdmitAnUnknownRun(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedCompleter{}, nil)
	_, err := a.TaskRoutingAct(t.Context(), "999", TaskRoutingAction{
		PartRetry: &TaskPartRetry{PartID: "t-missing", CapUSD: .25, QuoteID: "unapproved"},
	})
	if err == nil {
		t.Fatal("the rerun admitted an unknown run and an unapproved quote")
	}
}

func TestTaskPartRetryStartsJustTheSelectedPartAndKeepsSiblingResults(t *testing.T) {
	t.Setenv("CODEAF_TASK_BELT", "bash")
	dir := t.TempDir()
	engine := newBeltRunDouble("fresh worker output")
	registerBeltRunEngine(t, engine)
	a, _ := newTestAgent(t, beltRunCompleter{text: "fresh worker output"}, func(c *Config) {
		c.Workspace, c.Place = newTestRepo(t), Place{Dir: dir}
		c.SessionFile = filepath.Join(dir, placeTranscript)
		c.APIKey, c.Model = "fixture", "test/model"
		c.ModelPrice = func(string) (float64, float64, bool) { return .000001, .000001, true }
	})
	g := a.graph()
	id := g.reserve()
	key := strconv.FormatUint(id, 10)
	original, err := plandb.Open(g.planPath(), "run", key, "Original run", "", g.planChat())
	if err != nil {
		t.Fatal(err)
	}
	_, err = original.AddMany([]plandb.TaskSpec{
		{ID: "target", Title: "Target", Description: "Retry this work", Model: "test/model"},
		{ID: "sibling", Title: "Sibling", Description: "Keep this work"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"target", "sibling"} {
		if _, err := original.Claim(part, "worker"); err != nil {
			t.Fatal(err)
		}
		if _, err := original.Done(part, "worker", part+" result", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := original.CompleteRoot("original"); err != nil {
		t.Fatal(err)
	}
	_ = original.Close()
	a.publishRunRow(g, TaskNotice{ID: id, Title: "Original run", Model: "test/model", State: TaskDone,
		Copy: &TaskCopyRecord{Dir: a.config.Workspace, Ground: a.config.Workspace, CheckBase: headOf(t, a.config.Workspace), Mode: TaskModeWorktree}})
	p := TaskPartRetry{PartID: "t-target", CapUSD: .1, Estimate: true}
	got, err := a.TaskRoutingAct(t.Context(), key, TaskRoutingAction{PartRetry: &p})
	if err != nil || got.Part == nil || got.Part.QuoteID == "" {
		t.Fatalf("estimate = %+v, %v", got, err)
	}
	p.Estimate, p.Revision, p.QuoteID = false, got.Part.Revision, got.Part.QuoteID
	tampered := p
	tampered.CapUSD = .2
	if _, err := a.TaskRoutingAct(t.Context(), key, TaskRoutingAction{PartRetry: &tampered}); err == nil {
		t.Fatal("retry accepted changed cap")
	}
	got, err = a.TaskRoutingAct(t.Context(), key, TaskRoutingAction{PartRetry: &p})
	if err != nil || got.Part == nil || got.Part.Attempt == id || got.Part.Attempt == 0 {
		t.Fatalf("retry = %+v, %v", got, err)
	}
	<-engine.entered
	defer endBeltRun(t, a, engine)
	if !engine.spec.SinglePart || engine.spec.CostUSD != .1 || engine.spec.OneModel != "test/model" || len(engine.spec.Store.Tasks()) != 1 {
		t.Fatalf("retry engine got the wrong scope: %+v", engine.spec)
	}
	if len(got.Part.Siblings) != 1 || got.Part.Siblings[0].Result != "sibling result" {
		t.Fatalf("sibling outcomes = %+v", got.Part.Siblings)
	}
	if page, ok := a.PlanTaskPage("t-sibling"); !ok || page.Result != "sibling result" {
		t.Fatalf("original sibling was changed: %+v", page)
	}
	if _, err := a.TaskRoutingAct(t.Context(), key, TaskRoutingAction{PartRetry: &p}); err == nil {
		t.Fatal("retry accepted a used quote")
	}
}
