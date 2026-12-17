package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// THE OWNER CANNOT REMOVE THEMSELVES: the organization is claimed in their
// name, so removing their own account would leave every owner-only route with
// nobody who may use it. The refusal comes before anything is touched, so
// their sessions, their account and their workstreams stay as they were, and
// they still remove anyone else.
func TestTheOwnerCannotRemoveTheirOwnAccount(t *testing.T) {
	o := newWSOrg(t)
	o.create(t, "owner", api.WorkstreamNew{Name: "Launch plan"})
	refusal := func(path string) string {
		t.Helper()
		var body struct {
			Error string `json:"error"`
		}
		o.do(t, "owner", "DELETE", path, -1, nil, 422, &body)
		return body.Error
	}
	if got := refusal("/v1/people/owner/sessions?heir=abir"); got != "the organization's owner cannot be removed" {
		t.Fatalf("refusal = %q", got)
	}
	// Without a named heir, who takes the owner's workstreams is never asked.
	if got := refusal("/v1/people/owner/sessions"); got != "the organization's owner cannot be removed" {
		t.Fatalf("refusal = %q", got)
	}
	var me api.Me
	o.do(t, "owner", "GET", "/v1/me", -1, nil, 200, &me)
	if me.Handle != "owner" || !me.Operator {
		t.Fatalf("/v1/me signed in as %q, operator %v", me.Handle, me.Operator)
	}
	o.do(t, "owner", "DELETE", "/v1/people/mia/sessions", -1, nil, 200, nil)
}
