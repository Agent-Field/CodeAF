package serve

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A YES AT A MONTHLY CAP RUNS THE STEP AGAIN ONLY WHEN THE CAP NOW ALLOWS ITS
// QUOTE. The grant keeps the quote the door refused; the runner's check asks
// whether the repo, team and organization caps now leave room for it, and
// names the cap still in the way when they do not. The job's own budget is
// not this check: it has its own ask.
func TestTheCapCheckSaysWhetherTheRefusedQuoteNowFits(t *testing.T) {
	rg := newFactoryRig(t)
	setRepoCap := func(usd float64) {
		t.Helper()
		policy, _ := rg.st.OrgPolicy()
		policy.Factory.RepoMonthlyCapUSD = map[string]float64{"acme/api": usd}
		if _, err := rg.st.SavePolicy(policy, policy.Rev); err != nil {
			t.Fatal(err)
		}
	}
	setRepoCap(0.005)
	grant := api.FactoryModelGrant{Job: 30, Step: "build", Repo: "acme/api", StartedBy: "mia"}
	access := rg.grant(t, grant)
	grant.BudgetUSD = 0.001                                                    // the job's own budget, which the check leaves to its own ask
	if w := rg.call(access.Token, 100); w.Code != http.StatusPaymentRequired { // quoted $0.01
		t.Fatalf("call past the repo cap = %d %s", w.Code, w.Body)
	}
	var state api.FactoryModelGrantState
	r := rg.send(testRunnerToken, http.MethodGet, api.FactoryModelAccessPath+"/30", nil)
	if err := json.Unmarshal(r.Body.Bytes(), &state); err != nil || state.Limit != api.FactoryLimitRepo || state.QuoteUSD != 0.01 {
		t.Fatalf("grant state = %d %s, want the repo cap and the refused $0.01 quote", r.Code, r.Body)
	}
	check := func() api.FactoryModelGrantState {
		t.Helper()
		w := rg.send(testRunnerToken, http.MethodPost, api.FactoryCapCheckPath, api.FactoryCapCheck{Grant: grant, QuoteUSD: state.QuoteUSD})
		var got api.FactoryModelGrantState
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatalf("check = %d %s", w.Code, w.Body)
		}
		return got
	}
	if got := check(); got.State != api.FactoryGrantCapped || got.Limit != api.FactoryLimitRepo || got.Words == "" {
		t.Fatalf("unchanged cap = %+v, want capped by the repo", got)
	}
	setRepoCap(0.008) // raised, but $0.008 is still short of the $0.01 quote
	if got := check(); got.State != api.FactoryGrantCapped || got.Limit != api.FactoryLimitRepo {
		t.Fatalf("cap raised short of the quote = %+v, want still capped", got)
	}
	setRepoCap(0.05)
	if got := check(); got.State != api.FactoryGrantOpen || got.Words != "" {
		t.Fatalf("cap raised past the quote = %+v, want open (the job's own $0.001 budget is not this check)", got)
	}
	if w := rg.send(testSweafToken, http.MethodPost, api.FactoryCapCheckPath, api.FactoryCapCheck{Grant: grant}); w.Code == http.StatusOK {
		t.Fatalf("a node's access checked a cap: %d", w.Code)
	}
}
