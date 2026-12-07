package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// THE ADDRESS SOMEONE WAS INVITED AT IS THE OPERATOR'S TO READ. Priya sees
// Marco's invited email on People; Marco, reading the same list, does not.
func TestPeopleEmailIsTheOperatorsOnly(t *testing.T) {
	o := newInviteOrg(t)
	f := o.f
	_, gate := o.invite(t, o.priya, api.InviteNew{Email: "marco@agentfield.example", Name: "Marco"}, 201)
	marco := signInHandle(t, f.h, o.g, &f.now, "marco", gate)
	find := func(list api.People, handle string) api.Person {
		for _, p := range list.People {
			if p.Handle == handle {
				return p
			}
		}
		t.Fatalf("%s is not on the list", handle)
		return api.Person{}
	}
	var asOperator, asMarco api.People
	f.request(t, "GET", "/v1/people", o.priya, nil, 200, &asOperator)
	if got := find(asOperator, "marco").Email; got != "marco@agentfield.example" {
		t.Fatalf("operator read email = %q", got)
	}
	f.request(t, "GET", "/v1/people", marco, nil, 200, &asMarco)
	for _, p := range asMarco.People {
		if p.Email != "" {
			t.Fatalf("a member read %s's email", p.Handle)
		}
	}
}
