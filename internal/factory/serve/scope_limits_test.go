package serve

import (
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestProjectMonthlyCapIsRevisionedAndStopsServerAgent(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.serverMode(t, spaceRunner(1, &turns))
	ws := o.create(t, "abir", api.WorkstreamNew{Name: "Monthly cap"})
	path := "/v1/workstreams/" + ws.ID
	var limit api.ScopeLimit
	o.do(t, "mia", "GET", path+"/limits", -1, nil, 404, nil)
	o.do(t, "abir", "GET", path+"/limits", -1, nil, 200, &limit)
	rev := limit.Rev
	zero := float64(0)
	patch := api.ScopeLimitPut{Month: limit.Month, LimitUSD: &zero}
	o.do(t, "abir", "PUT", path+"/limits", rev, patch, 200, &limit)
	if !limit.AtLimit || limit.Rev != rev+1 || limit.Currency != "USD" {
		t.Fatalf("limit = %+v", limit)
	}
	o.do(t, "abir", "PUT", path+"/limits", rev, patch, 412, nil)
	var agent api.WorkstreamAgent
	o.do(t, "abir", "GET", path+"/agent", -1, nil, 200, &agent)
	if agent.CanTalk || agent.Cannot != errProjectMonthlyCap.Error() {
		t.Fatal("project can still spend")
	}
}

func TestProjectMonthlyCapResetsUsageAndKeepsLifetimeBudget(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.serverMode(t, spaceRunner(1, &turns))
	ws := o.create(t, "abir", api.WorkstreamNew{Name: "Independent budgets"})
	path := "/v1/workstreams/" + ws.ID
	capUSD := 1.0
	o.do(t, "abir", "PATCH", path, ws.Rev, api.WorkstreamPatch{BudgetUSD: &capUSD}, 200, &ws)
	var limit api.ScopeLimit
	o.do(t, "abir", "GET", path+"/limits", -1, nil, 200, &limit)
	patch := map[string]any{"month": limit.Month, "limit_usd": capUSD, "alert_thresholds": []int{90, 50}}
	o.do(t, "abir", "PUT", path+"/limits", ws.Rev, patch, 422, nil)
	patch["alert_thresholds"] = []int{50, 90}
	o.do(t, "abir", "PUT", path+"/limits", ws.Rev, patch, 200, &limit)
	if !slices.Equal(limit.AlertThresholds, []int{50, 90}) {
		t.Fatalf("configured thresholds = %v", limit.AlertThresholds)
	}
	o.do(t, "abir", "POST", path+"/agent/messages", -1, api.AgentMessageNew{Text: "hello"}, 202, nil)
	o.settle()
	o.do(t, "abir", "GET", path+"/limits", -1, nil, 200, &limit)
	if limit.SpentUSD != 1 || !limit.AtLimit || !slices.Equal(limit.ActiveAlertThresholds, []int{50, 90}) {
		t.Fatalf("monthly receipt = %+v", limit)
	}
	oldMonth := limit.Month
	reset, err := time.Parse(time.RFC3339, limit.ResetAt)
	if err != nil {
		t.Fatal(err)
	}
	o.now = reset
	o.do(t, "abir", "PUT", path+"/limits", limit.Rev, api.ScopeLimitPut{Month: oldMonth}, 412, nil)
	o.do(t, "abir", "GET", path+"/limits", -1, nil, 200, &limit)
	if limit.SpentUSD != 0 || limit.AtLimit || limit.Month == oldMonth || len(limit.ActiveAlertThresholds) != 0 {
		t.Fatalf("reset receipt = %+v", limit)
	}
	var agent api.WorkstreamAgent
	o.do(t, "abir", "GET", path+"/agent", -1, nil, 200, &agent)
	if agent.CanTalk || agent.Cannot != "This workstream has spent its budget." {
		t.Fatalf("lifetime budget was loosened: %+v", agent)
	}
}

func TestProjectFactoryPolicyOnlyAcceptsRevisionedManualMergeRestriction(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "abir", api.WorkstreamNew{Name: "Merge policy"})
	path := "/v1/workstreams/" + ws.ID + "/factory-policy"
	body := map[string]string{"merge_policy": "manual_only"}
	var receipt struct {
		Rev         int    `json:"rev"`
		MergePolicy string `json:"merge_policy"`
	}
	o.do(t, "mia", "GET", path, -1, nil, 404, nil)
	o.do(t, "abir", "GET", path, -1, nil, 200, &receipt)
	if receipt.MergePolicy != "inherit" {
		t.Fatalf("default merge policy = %q", receipt.MergePolicy)
	}
	o.do(t, "abir", "PUT", path, -1, body, 428, nil)
	o.do(t, "abir", "PUT", path, receipt.Rev, map[string]string{"merge_policy": "auto"}, 422, nil)
	rev := receipt.Rev
	o.do(t, "abir", "PUT", path, rev, body, 200, &receipt)
	if receipt.Rev != rev+1 || receipt.MergePolicy != "manual_only" {
		t.Fatalf("manual-only receipt = %+v", receipt)
	}
	o.do(t, "abir", "PUT", path, rev, body, 412, nil)
}

func TestProjectMonthlyCapSkipsOnlyItsPaidFactoryQueue(t *testing.T) {
	f := peopleV2Setup(t, api.FactoryTeam)
	capped := f.add(t, "owner")
	other := f.add(t, "owner")
	zero := 0.0
	_, err := f.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		const id = "ws_capped"
		all[id] = factory.OrgWorkstream{ID: id, Name: "Capped", Jobs: []int{capped.ID}, MonthlyLimitUSD: &zero}
		return []string{id}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var worker api.RunnerAttached
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", api.RunnerAttach{
		Runner: "mbp", Name: "mbp", Owner: "owner", Kind: api.RunnerMac,
		Checkouts: []api.Checkout{{Repo: "acme/api", Path: "/code/api"}},
	}, 201, &worker)
	var pull api.RunnerPull
	f.request(t, "GET", "/v1/runners/pull", worker.Credential, nil, 200, &pull)
	if pull.Lease.Job != other.ID {
		t.Fatalf("runner received job %d, want %d", pull.Lease.Job, other.ID)
	}
	saved, err := f.st.Get(capped.ID)
	if err != nil || saved.State != factory.StateQueued {
		t.Fatalf("capped job left the queue: %s (%v)", saved.State, err)
	}
}

func TestProjectMonthlySpendIncludesJobAttributedProjectReceipts(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "abir", api.WorkstreamNew{Name: "Spend receipts"})
	path := "/v1/workstreams/" + ws.ID
	o.do(t, "abir", "POST", path+"/spend", -1, map[string]any{"usd": 0.12, "job": 42}, 200, nil)
	var limit api.ScopeLimit
	o.do(t, "abir", "GET", path+"/limits", -1, nil, 200, &limit)
	if limit.SpentUSD != 0.12 {
		t.Fatalf("project receipts = %v, want 0.12", limit.SpentUSD)
	}
}
