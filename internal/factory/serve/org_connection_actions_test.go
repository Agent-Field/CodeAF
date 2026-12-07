package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestCopyPendingInviteKeepsOriginalLinkAndExpiry(t *testing.T) {
	o := newInviteOrg(t)
	made, _ := o.invite(t, o.priya, api.InviteNew{Name: "Lena"}, 201)
	path := "/v1/invites/" + made.Invite.ID + "/copy"
	joined, gate := o.invite(t, o.priya, api.InviteNew{Name: "Raj"}, 201)
	member := signInHandle(t, o.f.h, o.g, &o.f.now, "raj", gate)
	o.f.request(t, "GET", path, member, nil, 403, nil)
	o.f.request(t, "GET", "/v1/invites/"+joined.Invite.ID+"/copy", o.priya, nil, 422, nil)
	var copied struct {
		URL       string    `json:"url"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	o.f.request(t, "GET", path, o.priya, nil, 200, &copied)
	if copied.URL != made.URL || !copied.ExpiresAt.Equal(made.Invite.ExpiresAt) {
		t.Fatal("copy changed the invitation link or expiry")
	}
	o.f.now = made.Invite.ExpiresAt
	o.f.request(t, "GET", path, o.priya, nil, 422, nil)
	o.f.request(t, "DELETE", "/v1/invites/"+made.Invite.ID, o.priya, nil, 200, nil)
	o.f.request(t, "GET", path, o.priya, nil, 404, nil)
}

func TestPersonSessionRevocationRequiresSelfOrOperator(t *testing.T) {
	o := newInviteOrg(t)
	_, gate := o.invite(t, o.priya, api.InviteNew{Name: "Raj"}, 201)
	raj := signInHandle(t, o.f.h, o.g, &o.f.now, "raj", gate)
	path := "/v1/people/raj/sessions"
	var list api.PersonSessions
	o.f.request(t, "GET", "/v1/people/priya/sessions", raj, nil, 403, nil)
	o.f.request(t, "GET", path, raj, nil, 200, &list)
	if len(list.Sessions) != 1 || !list.Sessions[0].Current {
		t.Fatalf("self sessions: %+v", list.Sessions)
	}
	id := list.Sessions[0].ID
	o.f.request(t, "GET", path, o.priya, nil, 200, &list)
	if len(list.Sessions) != 1 || list.Sessions[0].Current || list.Sessions[0].ID != id {
		t.Fatalf("operator sessions: %+v", list.Sessions)
	}
	o.f.request(t, "DELETE", "/v1/people/priya/sessions/"+id, raj, nil, 403, nil)
	o.f.request(t, "DELETE", path+"/"+id, o.priya, nil, 200, nil)
	o.f.request(t, "DELETE", path+"/"+id, o.priya, nil, 404, nil)
	o.f.request(t, "GET", "/v1/me/sessions", raj, nil, 401, nil)
}
