package serve

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// Declining a one-person invite ends it for good: it reads declined after,
// can no longer start a sign-in, and the operator's invites show declined.
// A link for several people cannot be declined.
func TestDeclineEndsAOnePersonInvite(t *testing.T) {
	o := newInviteOrg(t)
	f := o.f
	made, _ := o.invite(t, o.priya, api.InviteNew{Name: "Nadia", Workstreams: []string{o.summit.ID}}, 201)
	_, out := joinLinkRequest(t, f.h, "POST", made.URL, "decline", nil)
	if out.State != "declined" {
		t.Fatalf("decline = %+v", out)
	}
	if _, again := joinLinkRequest(t, f.h, "POST", made.URL, "sign_in", nil); again.State != "declined" {
		t.Fatalf("a declined invite started a sign-in: %+v", again)
	}
	var list api.Invites
	f.request(t, "GET", "/v1/invites", o.priya, nil, 200, &list)
	if len(list.Invites) != 1 || list.Invites[0].State != api.InviteDeclined {
		t.Fatalf("invites = %+v", list.Invites)
	}
	shared, _ := f.makeLink(t, api.CreateAccessLink{MaxUses: 3})
	body, err := json.Marshal(api.FactoryAccessRequest{Link: shared.URL, Verb: "decline"})
	if err != nil {
		t.Fatal(err)
	}
	w := identityRequest(f.h, "POST", "/v1/factory-access", string(body), "", nil)
	if w.Code != 422 {
		t.Fatalf("declining a shared link = %d %s", w.Code, w.Body)
	}
}
