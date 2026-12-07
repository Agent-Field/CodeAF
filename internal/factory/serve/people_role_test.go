package serve

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A signed-in administrator names another member an admin or a member; the
// owner's own row never changes, and a member who is not an administrator
// cannot edit anyone's role.
func ownerRowOperator(people api.People) bool {
	for _, p := range people.People {
		if p.Handle == "owner" {
			return p.Operator
		}
	}
	return false
}

func TestOrganizationMemberRolesHaveOneAdministratorWritePath(t *testing.T) {
	o := newWSOrg(t)
	roleOf := func(people api.People, handle string) string {
		for _, p := range people.People {
			if p.Handle == handle {
				return p.Role
			}
		}
		return ""
	}
	status := func(who, method, path string, body any) (int, string) {
		t.Helper()
		text := ""
		if body != nil {
			data, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			text = string(data)
		}
		w := identityRequest(o.h, method, path, text, o.tokens[who], nil)
		return w.Code, w.Body.String()
	}

	var before api.People
	o.request(t, "GET", "/v1/people", o.tokens["owner"], nil, 200, &before)
	if !ownerRowOperator(before) {
		t.Fatal("the owner's row no longer says operator")
	}
	if got := roleOf(before, "owner"); got != "member" {
		t.Fatalf("the owner's role = %q, want the wire's ordinary member", got)
	}
	if got := roleOf(before, "abir"); got != "member" {
		t.Fatalf("a joined member's role = %q, want member", got)
	}

	var made api.Person
	o.request(t, "PUT", "/v1/people/abir/role", o.tokens["owner"], map[string]string{"role": "admin"}, 200, &made)
	if made.Handle != "abir" || made.Role != "admin" {
		t.Fatalf("made admin = %+v", made)
	}
	var after api.People
	o.request(t, "GET", "/v1/people", o.tokens["owner"], nil, 200, &after)
	if got := roleOf(after, "abir"); got != "admin" {
		t.Fatalf("after the write abir's role = %q, want admin", got)
	}

	// An administrator may name another member's role.
	var named api.Person
	o.request(t, "PUT", "/v1/people/mia/role", o.tokens["abir"], map[string]string{"role": "admin"}, 200, &named)
	if named.Role != "admin" {
		t.Fatalf("an admin could not name a role: %+v", named)
	}
	// A member who is not an administrator cannot.
	if code, _ := status("santosh", "PUT", "/v1/people/mia/role", map[string]string{"role": "member"}); code != 403 {
		t.Fatalf("a member edited a role: %d", code)
	}
	// Nobody edits the owner's role, and nobody edits their own.
	if code, _ := status("owner", "PUT", "/v1/people/owner/role", map[string]string{"role": "member"}); code != 422 {
		t.Fatalf("the owner was demoted: %d", code)
	}
	if code, _ := status("abir", "PUT", "/v1/people/abir/role", map[string]string{"role": "member"}); code != 422 {
		t.Fatalf("an administrator edited their own role: %d", code)
	}
	// Only the two roles exist.
	if code, body := status("owner", "PUT", "/v1/people/santosh/role", map[string]string{"role": "owner"}); code != 422 || !strings.Contains(body, "admin or member") {
		t.Fatalf("an invented role was accepted: %d %s", code, body)
	}
}
