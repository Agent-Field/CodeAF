package skills

import (
	"os"
	"path/filepath"
	"testing"
)

// A skill's read is its SKILL.md and the files beside it, never what a link
// inside it points at.
func TestReadListsOnlyTheSkillsOwnFiles(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: x\ndescription: d\n---\n"), 0o644))
	must(os.MkdirAll(filepath.Join(dir, "scripts"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "scripts", "run.sh"), []byte("echo"), 0o644))
	must(os.Symlink("/etc", filepath.Join(dir, "outside")))
	got, err := Read(dir)
	if err != nil || got.SkillMD == "" || len(got.Files) != 1 || got.Files[0] != "scripts/run.sh" {
		t.Fatalf("read = %+v (%v)", got, err)
	}
	if got.Sizes["scripts/run.sh"] != 4 || len(got.Sizes) != 1 {
		t.Fatalf("sizes = %v", got.Sizes)
	}
}
