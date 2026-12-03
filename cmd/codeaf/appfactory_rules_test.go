package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// factory.rules says who last changed the factory's rules and when, as the
// factory reports it, and says neither for rules that were never written.
func TestFactoryRulesSaysWhoChangedThemLastAndWhen(t *testing.T) {
	stub := newEditStub(t, api.Me{Mode: api.FactoryTeam})
	r := newEditWire(t, stub, false, api.FactoryTeam, prToken)
	if !strings.Contains(r.hello, appwire.FeatureFactoryRulesChangedBy) {
		t.Fatalf("hello does not announce %s: %s", appwire.FeatureFactoryRulesChangedBy, r.hello)
	}
	if !strings.Contains(r.hello, appwire.FeatureFactoryRulesAtBudgetLeased) {
		t.Fatalf("hello does not announce %s: %s", appwire.FeatureFactoryRulesAtBudgetLeased, r.hello)
	}
	if !strings.Contains(r.hello, appwire.FeatureFactoryRulesApprovers) {
		t.Fatalf("hello does not announce %s: %s", appwire.FeatureFactoryRulesApprovers, r.hello)
	}
	lists := `"rules":["keep the diff small"],"ask_first":[],"never":[]`
	stub.other = serveRaw(`{` + lists + `}`)
	var fresh map[string]any
	r.must("factory.rules", appwire.FactoryRef{Factory: r.id}, &fresh)
	for _, k := range []string{"changed_by", "changed_at"} {
		if _, ok := fresh[k]; ok {
			t.Fatalf("rules never written carry %s: %v", k, fresh)
		}
	}
	stub.other = serveRaw(`{` + lists + `,"changed_by":"owner","changed_at":"2026-10-11T12:00:00Z"}`)
	var got map[string]json.RawMessage
	r.must("factory.rules", appwire.FactoryRef{Factory: r.id}, &got)
	if string(got["changed_by"]) != `"owner"` || string(got["changed_at"]) != `"2026-10-11T12:00:00Z"` {
		t.Fatalf("changed_by %s changed_at %s", got["changed_by"], got["changed_at"])
	}
}

// factory.rules_set carries the factory's stopped_jobs when a save turned
// at_budget to stop and settled jobs already on the cap question; a reply
// without one carries none.
func TestFactoryRulesSetCarriesTheJobsAStopSettled(t *testing.T) {
	stub := newEditStub(t, api.Me{Mode: api.FactorySolo, Operator: true})
	r := newEditWire(t, stub, false, api.FactorySolo, prToken)
	if !strings.Contains(r.hello, appwire.FeatureFactoryRulesStoppedJobs) {
		t.Fatalf("hello does not announce %s: %s", appwire.FeatureFactoryRulesStoppedJobs, r.hello)
	}
	empty := []string{}
	stop := "stop"
	set := appwire.FactoryRulesSetParams{Factory: r.id, Rules: &empty, AskFirst: &empty, Never: &empty, AtBudget: &stop}
	stub.other = serveRaw(`{"rules":[],"ask_first":[],"never":[],"at_budget":"stop","stopped_jobs":2}`)
	var got map[string]json.RawMessage
	r.must("factory.rules_set", set, &got)
	if string(got["stopped_jobs"]) != "2" {
		t.Fatalf("stopped_jobs %s in %v", got["stopped_jobs"], got)
	}
	stub.other = serveRaw(`{"rules":[],"ask_first":[],"never":[],"at_budget":"stop"}`)
	got = nil
	r.must("factory.rules_set", set, &got)
	if _, ok := got["stopped_jobs"]; ok {
		t.Fatalf("a reply without a count carries stopped_jobs: %v", got)
	}
}
