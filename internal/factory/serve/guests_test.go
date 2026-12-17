package serve

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A guest invited to one project joins it and nothing else: they read that
// project, never another one, are refused organization routes, and are not
// one of the organization's members.
func TestAGuestReachesOnlyTheirProject(t *testing.T) {
	o := newInviteOrg(t)
	f := o.f
	o.invite(t, o.priya, api.InviteNew{Name: "Vera", Guest: true}, 422)
	o.invite(t, o.priya, api.InviteNew{Name: "Vera", Guest: true, Team: o.team.ID, Workstreams: []string{o.summit.ID}}, 422)
	made, gate := o.invite(t, o.priya, api.InviteNew{Name: "Vera", Guest: true, Workstreams: []string{o.summit.ID}}, 201)
	if !made.Invite.Guest {
		t.Fatalf("invite = %+v", made.Invite)
	}
	vera := signInHandle(t, f.h, o.g, &f.now, "vera", gate)
	f.request(t, "GET", "/v1/workstreams/"+o.summit.ID, vera, nil, 200, nil)
	f.request(t, "GET", "/v1/workstreams/"+o.product.ID, vera, nil, 404, nil)
	var list struct {
		Workstreams []api.Workstream `json:"workstreams"`
	}
	f.request(t, "GET", "/v1/workstreams", vera, nil, 200, &list)
	if len(list.Workstreams) != 1 || list.Workstreams[0].ID != o.summit.ID {
		t.Fatalf("guest's projects = %+v", list.Workstreams)
	}
	f.request(t, "GET", "/v1/members", vera, nil, 403, nil)
	f.request(t, "GET", "/v1/teams", vera, nil, 403, nil)
	var members api.Members
	f.request(t, "GET", "/v1/members", o.priya, nil, 200, &members)
	if slices.ContainsFunc(members.Members, func(m api.Member) bool { return m.Handle == "vera" }) {
		t.Fatal("a guest is listed as a member")
	}
}

func TestRevokingGuestLinkKeepsTheJoinerAGuest(t *testing.T) {
	o := newInviteOrg(t)
	made, gate := o.invite(t, o.priya, api.InviteNew{Name: "Vera", Guest: true, Workstreams: []string{o.summit.ID}}, 201)
	f := o.f
	vera := signInHandle(t, f.h, o.g, &f.now, "vera", gate)
	f.request(t, "DELETE", "/v1/access/links/"+made.Invite.ID, o.priya, nil, 200, nil)
	if got := identityRequest(f.h, "GET", "/v1/members", "", vera, nil).Code; got != 403 {
		t.Errorf("members after link revocation returned %d, want 403", got)
	}
	f.request(t, "GET", "/v1/workstreams/"+o.product.ID, vera, nil, 404, nil)
	f.request(t, "GET", "/v1/workstreams/"+o.summit.ID, vera, nil, 200, nil)
	var members api.Members
	f.request(t, "GET", "/v1/members", o.priya, nil, 200, &members)
	if slices.ContainsFunc(members.Members, func(m api.Member) bool { return m.Handle == "vera" }) {
		t.Fatal("revoking the link listed its guest as a member")
	}
}

func TestGuestWorkstreamMemberRoutes(t *testing.T) {
	o := newInviteOrg(t)
	_, gate := o.invite(t, o.priya, api.InviteNew{Name: "Vera", Guest: true, Workstreams: []string{o.summit.ID}}, 201)
	h := o.f.h
	vera := signInHandle(t, h, o.g, &o.f.now, "vera", gate)
	for _, tc := range []struct{ name, method, path, body string }{
		{"import", "POST", "/v1/workstreams/import", `{"from_local_id":"local-1","name":"Moved"}`},
		{"requestable", "GET", "/v1/workstreams/requestable", ""},
		{"request", "POST", "/v1/workstreams/" + o.product.ID + "/requests", `{"title":"Build release"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer "+vera)
			if h.guestRouteAllowed(r) {
				t.Errorf("guest allowed on %s", tc.path)
			}
			// Go straight to the handler, without the guest route check.
			w := httptest.NewRecorder()
			h.mux.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Errorf("handler returned %d, want 403", w.Code)
			}
			if got := identityRequest(h, tc.method, tc.path, tc.body, vera, nil).Code; got != 403 {
				t.Errorf("server returned %d, want 403", got)
			}
		})
	}
}

// A guest opens the pages of the project they were invited to, says they are
// there, and reads the feature list; a page of a project they weren't invited
// to stays absent, and presence on it is refused.
func TestAGuestOpensTheirProjectsPages(t *testing.T) {
	o := newInviteOrg(t)
	f := o.f
	_, gate := o.invite(t, o.priya, api.InviteNew{Name: "Vera", Guest: true, Workstreams: []string{o.summit.ID}}, 201)
	vera := signInHandle(t, f.h, o.g, &f.now, "vera", gate)
	var summit, product api.Workstream
	f.request(t, "GET", "/v1/workstreams/"+o.summit.ID, o.priya, nil, 200, &summit)
	f.request(t, "GET", "/v1/workstreams/"+o.product.ID, o.priya, nil, 200, &product)
	if len(summit.Pages) == 0 || len(product.Pages) == 0 {
		t.Fatalf("pages: summit %d, product %d", len(summit.Pages), len(product.Pages))
	}
	f.request(t, "GET", "/v1/docs/ws/"+o.summit.ID+"/page/"+summit.Pages[0].ID, vera, nil, 200, nil)
	f.request(t, "GET", "/v1/docs/ws/"+o.product.ID+"/page/"+product.Pages[0].ID, vera, nil, 404, nil)
	f.request(t, "GET", "/v1/features", vera, nil, 200, nil)
	f.request(t, "POST", "/v1/presence", vera, map[string]any{"item": map[string]string{"kind": "workstream", "id": o.summit.ID}}, 200, nil)
	if w := identityRequest(f.h, "POST", "/v1/presence", `{"item":{"kind":"workstream","id":"`+o.product.ID+`"}}`, vera, nil); w.Code < 400 {
		t.Fatalf("presence on an uninvited project = %d %s", w.Code, w.Body)
	}
	// Still no organization routes.
	f.request(t, "GET", "/v1/members", vera, nil, 403, nil)
	f.request(t, "GET", "/v1/events", vera, nil, 403, nil)
}
