package appwire

import (
	"context"
	"net/http"
	"slices"
	"testing"
)

type afiWireEngine struct {
	factoryEngine
	connection string
	request    OrgRequest
}

func (e *afiWireEngine) FactoryOrgCall(_ context.Context, connection string, request OrgRequest, _ any) error {
	e.connection, e.request = connection, request
	return nil
}

func TestAfiWireRoutesAndRevisions(t *testing.T) {
	e := &afiWireEngine{}
	for _, feature := range []string{FeatureAfiBrief, FeatureAfiToday, FeatureAfiSources, FeatureAfiGlance, FeatureAfiGlanceDay, FeatureAfiCalendarEventWords} {
		if !slices.Contains(helloFeatures(t, e), feature) {
			t.Errorf("hello omitted %s", feature)
		}
	}
	for _, tc := range []struct{ name, method, path, fields, rev string }{
		{"afi.brief.quote", http.MethodPost, "/v1/afi/brief/quote", `,"rev":0`, "0"},
		{"afi.brief.configure", http.MethodPut, "/v1/afi/brief/configure", `,"rev":1,"quote_id":"abc"`, "1"},
		{"afi.brief.get", http.MethodGet, "/v1/afi/brief?space=org", "", ""},
		{"afi.today.list", http.MethodGet, "/v1/afi/today?date=&space=org&timezone=America%2FToronto", `,"timezone":"America/Toronto"`, ""},
		{"afi.today.get", http.MethodGet, "/v1/afi/today/2026-11-30?space=org&timezone=UTC", `,"date":"2026-11-30","timezone":"UTC"`, ""},
		{"afi.glance", http.MethodGet, "/v1/afi/glance?timezone=Europe%2FLondon", `,"timezone":"Europe/London"`, ""},
		{"afi.sources.list", http.MethodGet, "/v1/afi/sources?space=org", "", ""},
		{"afi.sources.configure", http.MethodPut, "/v1/afi/sources/configure", `,"source":"github","rev":0`, "0"},
		{"afi.sources.snapshot", http.MethodGet, "/v1/afi/sources/snapshot?space=org", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := methods[tc.name].call(e, []byte(`{"connection":"c1","space":"org"`+tc.fields+`}`))
			if err != nil || e.connection != "c1" || e.request.Method != tc.method || e.request.Path != tc.path || e.request.IfMatch != tc.rev {
				t.Fatalf("connection=%s request=%+v error=%v", e.connection, e.request, err)
			}
		})
	}
	e.connection = ""
	_, err := methods["afi.brief.configure"].call(e, []byte(`{"connection":"c1","space":"org"}`))
	if err == nil || e.connection != "" {
		t.Fatal("missing revision reached the organization")
	}
}
