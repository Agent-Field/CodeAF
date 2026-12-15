package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPullRequest(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "codeaf-changes.exe")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build checker: %v\n%s", err, out)
	}

	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	dir := filepath.Join(root, defaultDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	commit := func() {
		git("add", "--", defaultDir)
		git("-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "--no-gpg-sign", "-qm", "entries")
	}
	write(t, dir, "82-old.md", good)
	commit()
	git("tag", "before-frozen")
	frozen := frozenNames()[0]
	write(t, dir, frozen, unnumberedBody)
	commit()
	git("tag", "base")

	check := func(want []string, args ...string) {
		t.Helper()
		cmd := exec.Command(bin, append([]string{"check"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if (err != nil) != (len(want) > 0) {
			t.Errorf("check %v: %v\n%s", args, err, out)
		}
		for _, s := range want {
			if !strings.Contains(string(out), s) {
				t.Errorf("check %v: missing %q in %s", args, s, out)
			}
		}
	}
	pr := []string{"--pr", "3115", "--base", "base"}
	check([]string{"make changelog-new PR=3115"}, pr...)
	check(nil, append(pr, "--allow-empty")...)
	check([]string{"cannot list change entries"}, "--pr", "3115", "--base", "missing")
	check([]string{"--base"}, "--pr", "3115")

	const fix = ": rename the file to 3115-<slug>.md and set `pr: 3115`"
	check([]string{frozen + fix}, "--pr", "3115", "--base", "before-frozen")

	issue := strings.Replace(good, "pr: 82", "pr: 1199", 1)
	correct := strings.Replace(good, "pr: 82", "pr: 3115", 1)
	write(t, dir, "1199-manual.md", issue)
	commit()
	check(nil)
	check([]string{"1199-manual.md" + fix}, pr...)
	check([]string{"1199-manual.md" + fix}, append(pr, "--allow-empty")...)

	if err := os.Rename(filepath.Join(dir, "1199-manual.md"), filepath.Join(dir, "3115-manual.md")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "3115-manual.md", correct)
	write(t, dir, "82-old.md", good+"Edited in this PR.\n")
	commit()
	check(nil, pr...)

	write(t, dir, "3115-field.md", issue)
	write(t, dir, "1199-name.md", correct)
	commit()
	check([]string{"3115-field.md" + fix, "1199-name.md" + fix}, pr...)
}
