package serve

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestLiveBatchReadsFloorOnceAndRefreshesAccess(t *testing.T) {
	o := jobOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Shared job"})
	job := o.santoshJob(t, ws.ID)
	shares := []api.Share{{Kind: "person", ID: "abir", Role: "view"}}
	path := "/v1/workstreams/" + ws.ID + "/shares"
	o.do(t, "santosh", "PUT", path, -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	r := httptest.NewRequest("GET", "/v1/events", nil)
	r.Header.Set("Authorization", "Bearer "+o.tokens["abir"])
	loads := 0
	load := o.h.seam.Load
	o.h.seam.Load = func() (factory.Snapshot, error) { loads++; return load() }
	body, err := json.Marshal(record.Event{Job: job.ID, Object: "job", Handle: "santosh"})
	if err != nil {
		t.Fatal(err)
	}
	events := []live.Event{
		{ID: "one", Kind: "activity", Job: job.ID, Data: body},
		{ID: "two", Kind: "activity", Job: job.ID, Data: body},
		{ID: "three", Kind: "job", Job: job.ID, Data: json.RawMessage(`{}`)},
	}
	deliver := func(want bool) {
		t.Helper()
		loads = 0
		w := httptest.NewRecorder()
		if !o.h.sendLive(w, r, events, "") {
			t.Fatal("delivery failed")
		}
		if got := strings.Contains(w.Body.String(), "id: three"); got != want {
			t.Fatalf("job event visible = %v; want %v: %s", got, want, w.Body)
		}
		if loads != 1 {
			t.Errorf("loaded entire floor %d times in one batch; want 1", loads)
		}
	}
	deliver(true)
	shares = []api.Share{}
	o.do(t, "santosh", "PUT", path, -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	deliver(false)
	shares = []api.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", path, -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	deliver(true)
	// Team membership and role definitions are also fresh at each delivery,
	// even when the event stream is the same HTTP request.
	shares = []api.Share{{Kind: "team", ID: "tm_platform", Role: "view"}}
	o.do(t, "santosh", "PUT", path, -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	deliver(true)
	o.do(t, "owner", "DELETE", "/v1/teams/tm_platform/members/abir", -1, nil, 200, nil)
	deliver(false)
	o.do(t, "owner", "PUT", "/v1/teams/tm_platform/members/abir", -1, nil, 200, nil)
	deliver(true)
	o.setAccessPolicy(t, func(p *acl.Policy) {
		p.Roles = append(p.Roles, acl.Role{Name: "observer", Verbs: []string{acl.VerbView, acl.VerbRun}})
	})
	shares = []api.Share{}
	o.do(t, "santosh", "PUT", path, -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	grants := accessWorkstreamPath(ws.ID) + "/grants"
	var grant acl.Grant
	o.do(t, "santosh", "POST", grants, -1, personGrant("abir", "observer"), 201, &grant)
	checkRun := func(want bool) {
		t.Helper()
		var resource api.OrgResource
		o.do(t, "abir", "GET", accessWorkstreamPath(ws.ID), -1, nil, 200, &resource)
		if slices.Contains(resource.MyVerbs, acl.VerbRun) != want {
			t.Fatalf("role verbs = %v; want run=%v", resource.MyVerbs, want)
		}
	}
	checkRun(true)
	deliver(true)
	o.setAccessPolicy(t, func(p *acl.Policy) {
		for i := range p.Roles {
			if p.Roles[i].Name == "observer" {
				p.Roles[i].Verbs = []string{acl.VerbView}
			}
		}
	})
	checkRun(false)
	deliver(true)
	o.do(t, "santosh", "DELETE", grants+"/"+grant.ID, -1, nil, 204, nil)
	deliver(false)
	shares = []api.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", path, -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	deliver(true)
	o.h.seam.Load = func() (factory.Snapshot, error) { loads++; return factory.Snapshot{}, errors.New("unreadable floor") }
	deliver(false)
	o.h.seam.Load = func() (factory.Snapshot, error) { loads++; return load() }
	deliver(true)
}

func BenchmarkEventsLoggedFloor(b *testing.B) {
	st := benchmarkEventStore(b)
	h := New(factory.Seam{Load: func() (factory.Snapshot, error) { items, err := st.List(); return factory.Snapshot{Items: items}, err }}, Config{Store: st, AccessToken: "owner", Mode: api.FactoryTeam})
	b.Cleanup(h.Close)
	r := httptest.NewRequest("GET", "/v1/events", nil)
	r.Header.Set("Authorization", "Bearer owner")
	events := make([]live.Event, 20)
	for i := range events {
		events[i] = live.Event{ID: itoa(i + 1), Kind: "job", Job: i + 1, Data: json.RawMessage(`{}`)}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if !h.sendLive(httptest.NewRecorder(), r, events, "") {
			b.Fatal("delivery failed")
		}
	}
}

func benchmarkEventStore(b *testing.B) *store.Store {
	b.Helper()
	st, err := store.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	if _, err := st.ChangeRunnerSettings(func(*store.RunnerSettings) error { return nil }); err != nil {
		b.Fatal(err)
	}
	for range 200 {
		if _, err := st.Create(factory.Item{Title: "logged job", Repo: "acme/api", Stream: &factory.Stream{Log: []factory.LogLine{{Text: "output"}}}}); err != nil {
			b.Fatal(err)
		}
	}
	return st
}
