package skills

import (
	"testing"
	"time"
)

// L08/L09: each turn's skills are kept in the profile and counted per skill,
// in all and since a given time; a turn with no skills keeps nothing.
func TestSkillUsesAreKeptAndCounted(t *testing.T) {
	dir := t.TempDir()
	may := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for _, u := range []Use{{At: may, Chat: "a", Skills: []string{"cite"}}, {At: dec, Chat: "b", Skills: []string{"Cite", "web-search"}}, {At: dec, Chat: "c"}} {
		if err := RecordUse(dir, u.Chat, u.Skills, u.At); err != nil {
			t.Fatal(err)
		}
	}
	uses, err := ReadUses(dir)
	if err != nil || len(uses) != 2 {
		t.Fatalf("uses = %+v, %v", uses, err)
	}
	all, recent, last := UseCount(uses, "cite", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if all != 2 || recent != 1 || !last.Equal(dec) {
		t.Fatalf("cite: all %d recent %d last %v", all, recent, last)
	}
	if got, err := ReadUses(t.TempDir()); err != nil || got != nil {
		t.Fatalf("no log = %v, %v", got, err)
	}
}
