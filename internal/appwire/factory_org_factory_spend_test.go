package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// cannedOrgEngine records each request and answers it with a fixed body, as
// the organization's server would.
type cannedOrgEngine struct {
	factoryEngine
	got    []OrgRequest
	answer string
}

func (e *cannedOrgEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	e.got = append(e.got, req)
	return json.Unmarshal([]byte(e.answer), out)
}

// THE FACTORY LEDGER IS THREE FIXED READS (hello org_factory_spend): the app
// names the grouping, window or job and nothing else; the server's answer
// comes back whole, and its lists are lists, never null.
func TestOrgFactorySpendForwardsThreeFixedReads(t *testing.T) {
	cases := []struct {
		method, params, answer, path string
	}{
		{"factory.org_factory_spend", `{"connection":"c1","by":"repo","window":"30d"}`,
			`{"by":"repo","window":"30d","since":"x","scope":"mine","usd":1.5,"rows":[{"key":"acme/api","usd":1.5,"quote_usd":1,"calls":2,"over_quote":1}]}`,
			"/v1/factory/spend?by=repo&window=30d"},
		{"factory.org_factory_spend", `{"connection":"c1"}`, `{"by":"job","window":"month","rows":null}`, "/v1/factory/spend?by=job&window=month"},
		{"factory.org_factory_spend_job", `{"connection":"c1","job":40}`,
			`{"job":40,"repo":"acme/api","usd":0.56,"quote_usd":0.1,"over_quote":1,"calls":[{"at":"t","model":"m","tokens_in":3,"tokens_out":4,"quote_usd":0.1,"usd":0.56,"over_quote":true}]}`,
			"/v1/factory/spend/jobs/40"},
		{"factory.org_factory_spend_top", `{"connection":"c1","window":"month"}`, `{"window":"month","jobs":null}`, "/v1/factory/spend/top?window=month"},
	}
	for _, c := range cases {
		e := &cannedOrgEngine{answer: c.answer}
		out, err := methods[c.method].call(e, json.RawMessage(c.params))
		if err != nil {
			t.Fatalf("%s: %v", c.method, err)
		}
		if len(e.got) != 1 || e.got[0].Method != http.MethodGet || e.got[0].Path != c.path {
			t.Fatalf("%s: requests %+v, want GET %s", c.method, e.got, c.path)
		}
		b, err := json.Marshal(out)
		var m map[string]any
		if err != nil || json.Unmarshal(b, &m) != nil {
			t.Fatalf("%s: answer %s, err %v", c.method, b, err)
		}
		for _, list := range []string{"rows", "calls", "jobs", "repos", "people", "teams"} {
			if v, ok := m[list]; ok && v == nil {
				t.Fatalf("%s: %s is null in %s", c.method, list, b)
			}
		}
		if c.method == "factory.org_factory_spend_job" {
			var j struct {
				Calls []struct {
					USD       float64 `json:"usd"`
					OverQuote bool    `json:"over_quote"`
				} `json:"calls"`
			}
			_ = json.Unmarshal(b, &j)
			if len(j.Calls) != 1 || j.Calls[0].USD != 0.56 || !j.Calls[0].OverQuote {
				t.Fatalf("job answer not passed through: %s", b)
			}
		}
	}
	if h := withFactoryOrgSpendFeature(Hello{}, &cannedOrgEngine{}); len(h.Features) != 1 || h.Features[0] != FeatureOrgFactorySpend {
		t.Fatalf("announced %v", h.Features)
	}
	if h := withFactoryOrgSpendFeature(Hello{}, &factoryEngine{}); len(h.Features) != 0 {
		t.Fatalf("an engine with no organization announced %v", h.Features)
	}
}

// The app checks what it forwards: an unknown grouping or window, or a job that
// is not a positive number, never reaches the server.
func TestOrgFactorySpendRefusesBadParams(t *testing.T) {
	for method, params := range map[string]string{
		"factory.org_factory_spend":     `{"connection":"c1","by":"chat"}`,
		"factory.org_factory_spend_top": `{"connection":"c1","window":"7d"}`,
		"factory.org_factory_spend_job": `{"connection":"c1","job":0}`,
	} {
		e := &cannedOrgEngine{answer: `{}`}
		if _, err := methods[method].call(e, json.RawMessage(params)); err == nil || len(e.got) != 0 {
			t.Fatalf("%s %s: err %v, requests %+v", method, params, err, e.got)
		}
	}
}
