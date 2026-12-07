package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A PERSON LINKS ONLY THEIR OWN OUTSIDE ACCOUNT, BY PROOF FROM THAT ACCOUNT:
// the code they are given is posted from Slack, the Slack trigger reports the
// sender's verified id, and only then can they confirm it. Nobody links
// another person, an account belongs to one person, and the operator may read
// and revoke a person's links the way they read and revoke sign-ins.
func TestIdentityLinkNeedsProofFromTheAccountAndOnlyItsOwnerConfirms(t *testing.T) {
	o := newWSOrg(t)
	const mine = "/v1/people/santosh/identity-links"
	var started factory.IdentityLinkStarted
	o.do(t, "santosh", "POST", mine, -1, map[string]string{"provider": "zendesk"}, 422, nil)
	o.do(t, "abir", "POST", mine, -1, map[string]string{"provider": "slack"}, 403, nil)
	o.do(t, "owner", "POST", mine, -1, map[string]string{"provider": "slack"}, 403, nil)
	o.do(t, "santosh", "POST", mine, -1, map[string]string{"provider": "slack"}, 201, &started)
	if started.Code == "" || started.Link.State != factory.IdentityLinkPending || started.Link.Account != "" || started.Link.ExpiresAt == nil {
		t.Fatalf("started = %+v", started)
	}
	confirm := mine + "/" + started.Link.ID + "/confirm"
	// Nothing came from Slack yet: there is nothing to confirm.
	o.do(t, "santosh", "POST", confirm, -1, nil, 409, nil)

	// A wrong code proves nothing; the right one proves the sender's account once.
	if ok, err := o.st.ProveIdentityLink("slack", "T1:U9", "codeaf-link-aaaaaaaaaa", o.h.now()); err != nil || ok {
		t.Fatalf("a wrong code proved a link: %v %v", ok, err)
	}
	if ok, err := o.st.ProveIdentityLink("slack", "T1:U1", started.Code, o.h.now()); err != nil || !ok {
		t.Fatalf("the posted code did not prove the link: %v %v", ok, err)
	}
	if ok, _ := o.st.ProveIdentityLink("slack", "T1:U2", started.Code, o.h.now()); ok {
		t.Fatal("a used code proved a second account")
	}

	// Someone else may not confirm it, not even the operator.
	o.do(t, "abir", "POST", confirm, -1, nil, 403, nil)
	o.do(t, "owner", "POST", confirm, -1, nil, 403, nil)
	var linked factory.IdentityLink
	o.do(t, "santosh", "POST", confirm, -1, nil, 200, &linked)
	if linked.State != factory.IdentityLinkLinked || linked.Account != "T1:U1" || linked.LinkedAt == nil {
		t.Fatalf("linked = %+v", linked)
	}

	// The same Slack account cannot be claimed by a second person.
	var abirs factory.IdentityLinkStarted
	o.do(t, "abir", "POST", "/v1/people/abir/identity-links", -1, map[string]string{"provider": "slack"}, 201, &abirs)
	if ok, _ := o.st.ProveIdentityLink("slack", "T1:U1", abirs.Code, o.h.now()); ok {
		t.Fatal("a second person proved an account that is already linked")
	}

	// Reads: the person and the operator, nobody else.
	var list factory.IdentityLinks
	o.do(t, "abir", "GET", mine, -1, nil, 403, nil)
	o.do(t, "owner", "GET", mine, -1, nil, 200, &list)
	o.do(t, "santosh", "GET", mine, -1, nil, 200, &list)
	if len(list.Links) != 1 || list.Links[0].ID != linked.ID || list.Links[0].Account != "T1:U1" {
		t.Fatalf("list = %+v", list)
	}

	// The operator revokes; the account is free for its real owner again.
	o.do(t, "abir", "DELETE", mine+"/"+linked.ID, -1, nil, 403, nil)
	o.do(t, "owner", "DELETE", mine+"/"+linked.ID, -1, nil, 204, nil)
	o.do(t, "santosh", "DELETE", mine+"/"+linked.ID, -1, nil, 404, nil)
	o.do(t, "santosh", "GET", mine, -1, nil, 200, &list)
	if len(list.Links) != 0 {
		t.Fatalf("a revoked link is still listed: %+v", list)
	}
}
