package serve

import (
	"slices"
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
