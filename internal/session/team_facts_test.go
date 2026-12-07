package session

import (
	"strings"
	"testing"
)

// A MANAGER NEVER INVENTS THE PERSON'S FACTS. The live bakery crew's manager
// briefed its members with a business name, an address, a phone number and a
// price list nobody gave it, under "use exactly". Its page says where a fact
// may come from and what a missing one becomes (a blank written for the
// person), and a member's page says a blank stays a blank in its work.
func TestCrewPagesKeepMissingFactsAsBlanks(t *testing.T) {
	manager := teamRoleBlock([]teamRole{{id: "t1", name: "Bakery Copy Crew", manager: true, managed: true}}, nil, false)
	for _, want := range []string{"the person's words, a file you read or a tool's answer", "[Add your address]", "keep it blank"} {
		if !strings.Contains(manager, want) {
			t.Errorf("the manager's page lacks %q:\n%s", want, manager)
		}
	}
	member := teamRoleBlock([]teamRole{{id: "t1", name: "Bakery Copy Crew", handle: "copy", managed: true}}, nil, false)
	if !strings.Contains(member, "[Add your address]") || !strings.Contains(member, "never fill it in") {
		t.Errorf("the member's page does not say a blank stays a blank:\n%s", member)
	}
}
