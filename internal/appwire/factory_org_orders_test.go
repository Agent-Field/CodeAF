package appwire

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

func TestOrganizationOrderTrustWire(t *testing.T) {
	e := &orgAccessEngine{}
	if !slices.Contains(withFactoryOrgOrdersFeature(Hello{}, e).Features, "org_order_trust") {
		t.Error("organization order trust capability missing from hello")
	}
	for _, tc := range []struct {
		name, params, method, path, rev, body string
	}{
		{"factory.org_orders.change", `{"connection":"c1","ws":"ws_1","id":"or_1","rev":3,"trust":"asks_first"}`, http.MethodPatch, "/v1/workstreams/ws_1/orders/or_1", "3", `{"trust":"asks_first"}`},
		{"orders.events", `{"connection":"c1","ws":"ws_1","id":"or_1"}`, http.MethodGet, "/v1/workstreams/ws_1/orders/or_1/events", "", "null"},
		{"orders.run_draft", `{"connection":"c1","ws":"ws_1","id":"or_1","run":4}`, http.MethodGet, "/v1/workstreams/ws_1/orders/or_1/runs/4/draft", "", "null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, ok := methods[tc.name]
			if !ok {
				t.Fatalf("missing %s", tc.name)
			}
			e.got = nil
			if _, err := m.call(e, json.RawMessage(tc.params)); err != nil {
				t.Fatal(err)
			}
			if len(e.got) != 1 {
				t.Fatalf("requests = %+v", e.got)
			}
			got := e.got[0]
			body, err := json.Marshal(got.Body)
			if err != nil || string(body) != tc.body || got.Method != tc.method || got.Path != tc.path || got.IfMatch != tc.rev {
				t.Fatalf("request = %+v, body = %s, marshal error = %v", got, body, err)
			}
		})
	}
}
