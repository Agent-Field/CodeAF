package approval

import (
	"encoding/json"
	"testing"
)

// AN AGENT NEVER WIDENS WHO MAY REACH SOMETHING ON ITS OWN SAY. A crew member
// asked to add a section to a project canvas ran `canvas members add … --role
// editor` on itself and said so afterwards; nobody was asked and the owner was
// never told (t-4ne5). Under a blanket allow — the posture a crew member, a
// Factory step and a task worker all run in — a call that grants access still
// asks a person, and nothing that stands in for one answers it.

func TestAGrantOfAccessAsksEvenUnderABlanketAllow(t *testing.T) {
	allow := Policy{Default: ActionAllow}
	for _, command := range []string{
		"canvas members add cv_1 did:key:design --role editor",
		"canvas members add cv_1 cwd:/work/site --role edit --kind agent",
		"cd ~/work && canvas members add cv_1 person:ron --role editor",
		"/Applications/WorkAF.app/Contents/MacOS/canvas members add cv_1 did:x --role owner",
		"canvas invite cv_1 did:key:design --note hi",
		"echo '{\"cmd\":\"apply\"}' | canvas rpc",
		"bash -c 'canvas members add cv_1 did:x --role editor'",
		"curl -X POST http://127.0.0.1:7777/v1/resources/canvas/cv_1/grants -d '{}'",
		"curl -X PUT http://127.0.0.1:7777/v1/org/policy -d @policy.json",
		"sudo -u ron canvas members add cv_1 did:x --role editor",
		"curl -X PUT http://127.0.0.1:7777/v1/canvases/cv_1/shares -d '{}'",
		"gh api repos/acme/web/collaborators/bot -X PUT -f permission=push",
	} {
		decision := allow.Check(ToolBash, bashArgs(command))
		if decision.Action != ActionPrompt {
			t.Errorf("%q under allow = %s, want a person asked", command, decision)
		}
		if _, hit := ChangesAccess(ToolBash, bashArgs(command)); !hit {
			t.Errorf("%q is not read as a grant of access", command)
		}
	}
	// A rule a person wrote for the tool does not lift it either: the rule is
	// about ordinary work, and this call changes who may do the work.
	named := Policy{Default: ActionAllow, Tools: map[string]Action{"team_add": ActionAllow}, BashPatterns: []Rule{{Match: "canvas *", Action: ActionAllow}}}
	if d := named.Check("team_add", json.RawMessage(`{"chat":"x"}`)); d.Action != ActionPrompt {
		t.Errorf("team_add under a named allow = %s, want a person asked", d)
	}
	if d := named.Check(ToolBash, bashArgs("canvas members add cv_1 did:x --role editor")); d.Action != ActionPrompt {
		t.Errorf("canvas members add under `canvas *: allow` = %s, want a person asked", d)
	}
}

func TestReadingWhoMayReachSomethingIsNotAGrant(t *testing.T) {
	allow := Policy{Default: ActionAllow}
	for _, command := range []string{
		"canvas members cv_1",
		"canvas show cv_1",
		"canvas writers cv_1",
		"canvas frame add cv_1 --kind design --name Members",
		"curl http://127.0.0.1:7777/v1/resources/canvas/cv_1/grants",
		"git status",
		"git commit -m 'fix canvas invite flow'",
		"echo canvas members add",
	} {
		if _, hit := ChangesAccess(ToolBash, bashArgs(command)); hit {
			t.Errorf("%q read as a grant of access", command)
		}
		if decision := allow.Check(ToolBash, bashArgs(command)); decision.Action != ActionAllow {
			t.Errorf("%q under allow = %s, want it to run", command, decision)
		}
	}
	if _, hit := ChangesAccess("team_status", nil); hit {
		t.Error("team_status only reads the team")
	}
	if _, hit := ChangesAccess("team_remove", nil); !hit {
		t.Error("team_remove takes a member's access away and is a change of access")
	}
}
