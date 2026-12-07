package serve

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// HOW A MEMBER CAME IN STAYS READABLE AFTER GOT IT: the welcome line goes
// (show false) but who invited them, the projects and team the invite gave
// them, and when they joined are still the caller's own to read. Someone who
// came in another way reads no provenance at all.
func TestWelcomeKeepsInviteProvenanceAfterGotIt(t *testing.T) {
	o := newInviteOrg(t)
	f := o.f
	_, gate := o.invite(t, o.priya, api.InviteNew{Email: "marco@agentfield.example", Name: "Marco", Team: o.team.ID,
		Workstreams: []string{o.product.ID}}, 201)
	marco := signInHandle(t, f.h, o.g, &f.now, "marco", gate)
	joined := f.now

	read := func(who string) api.Welcome {
		t.Helper()
		var out api.Welcome // fresh each read: a kept field must come from this answer
		raw := f.request(t, "GET", "/v1/me/welcome", who, nil, 200, nil)
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := read(marco)
	if !before.Show || before.InvitedBy != "priya" || before.JoinedAt == nil || before.JoinedAt.After(joined) {
		t.Fatalf("welcome before Got it = %+v", before)
	}
	f.request(t, "POST", "/v1/me/welcome/seen", marco, nil, 200, nil)
	after := read(marco)
	if after.Show {
		t.Fatalf("the welcome line came back after Got it: %+v", after)
	}
	if after.InvitedBy != "priya" || after.TeamName != "Engineering team" || strings.Join(after.WorkstreamNames, ",") != "AgentField" ||
		after.JoinedAt == nil || !after.JoinedAt.Equal(*before.JoinedAt) {
		t.Fatalf("provenance after Got it = %+v", after)
	}
	other := read(o.priya)
	if other.Show || other.InvitedBy != "" || len(other.Workstreams) != 0 || other.JoinedAt != nil {
		t.Fatalf("someone who came in another way read provenance: %+v", other)
	}
}
