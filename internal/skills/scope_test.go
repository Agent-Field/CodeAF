package skills

import "testing"

// A person's skill defaults are kept per profile: a skill set on for new
// chats is listed by NewChatDefaults, a script posture is kept, and an
// unknown posture is refused.
func TestPersonalSkillScopeKeepsDefaultsAndPosture(t *testing.T) {
	dir := t.TempDir()
	if got := NewChatDefaults(dir); len(got) != 0 {
		t.Fatalf("defaults before any = %v", got)
	}
	if _, err := SetScope(dir, "release-notes", Scope{NewChats: true, Scripts: ScriptsAsk}); err != nil {
		t.Fatal(err)
	}
	if _, err := SetScope(dir, "audit", Scope{Scripts: ScriptsDisabled}); err != nil {
		t.Fatal(err)
	}
	if _, err := SetScope(dir, "x", Scope{Scripts: "sometimes"}); err == nil {
		t.Fatal("an unknown script posture was kept")
	}
	if got := NewChatDefaults(dir); len(got) != 1 || got[0] != "release-notes" {
		t.Fatalf("defaults = %v", got)
	}
	all, err := Scopes(dir)
	if err != nil || all["audit"].Scripts != ScriptsDisabled || all["audit"].NewChats {
		t.Fatalf("scopes = %+v %v", all, err)
	}
	if _, err := SetScope(dir, "audit", Scope{}); err != nil {
		t.Fatal(err)
	}
	if all, _ = Scopes(dir); len(all) != 1 {
		t.Fatalf("a default scope should be forgotten: %+v", all)
	}
}
