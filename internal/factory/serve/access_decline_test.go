package serve

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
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
	// joinLinkRequest takes only a 200, so the refusal is sent by hand.
	data, _ := json.Marshal(api.FactoryAccessRequest{Link: shared.URL, Verb: "decline"})
	r := httptest.NewRequest("POST", "/v1/factory-access?link="+url.QueryEscape(shared.URL), strings.NewReader(string(data)))
	r.RemoteAddr = "203.0.113.12:4567"
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 422 {
		t.Fatalf("declining a shared link = %d %s", w.Code, w.Body)
	}
}
