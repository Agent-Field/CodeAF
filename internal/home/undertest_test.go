package home

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestNothingHereResolvesTheRootThisBinaryInherited is the law of undertest.go
// asked of the ambient environment: this test sets nothing, moves nothing and
// pins nothing, so what it reads is exactly what a test binary is handed when
// it starts. Against the tree before the gate, both of these named the state
// root of the person running the suite.
func TestNothingHereResolvesTheRootThisBinaryInherited(t *testing.T) {
	if got := Dir(); Contains(inherited, got) {
		t.Errorf("the state root of whoever ran this resolved to %q; a test binary is entitled to none of it", got)
	}
	if got := Join("v3", "tasks"); Contains(inherited, got) {
		t.Errorf("a file inside the state root of whoever ran this resolved to %q", got)
	}
	if got, want := Dir(), quarantine; got != want {
		t.Errorf("an unpinned test binary got %q, want the throwaway root %q", got, want)
	}
}

// TestTheThrowawayRootIsNobodysHome is the half that makes the redirection safe
// rather than merely different: a quarantine directory that happened to sit
// under the person's own root would be the same defect one level down.
func TestTheThrowawayRootIsNobodysHome(t *testing.T) {
	if Contains(inherited, quarantine) {
		t.Fatalf("the throwaway root %q is inside the inherited root %q", quarantine, inherited)
	}
	// Named for this process, so two packages running beside each other never
	// share one root — which is how session node journals collided (#187).
	if !strings.Contains(filepath.Base(quarantine), "codeaf-test-home-") {
		t.Errorf("the throwaway root %q does not say what it is", quarantine)
	}
}

// TestARootTheTestChoseIsTheRootItGets is why the gate can be this blunt: what
// is refused is a root NOBODY CHOSE. Every test in this repository that points
// CODEAF_HOME at a directory of its own, and every package that moves HOME for
// its whole run the way internal/session does, must keep working unchanged.
func TestARootTheTestChoseIsTheRootItGets(t *testing.T) {
	chosen := t.TempDir()
	t.Setenv(EnvVar, chosen)
	if got, want := Dir(), chosen; got != want {
		t.Errorf("a root the test chose gave %q, want %q", got, want)
	}

	// Moving HOME alone is the other way a package says where its state goes,
	// and it has to reach the same answer: internal/session moves HOME and NOT
	// CODEAF_HOME on purpose, so that its own tests keep their separate roots.
	t.Setenv(EnvVar, "")
	login := t.TempDir()
	setTestLogin(t, login)
	if got, want := Dir(), DefaultUnder(login); got != want {
		t.Errorf("a login the test moved gave %q, want %q", got, want)
	}
}

// TestTheWholeInheritedRootIsRefusedAndNothingBeside covers the two edges of
// the comparison: everything under the root a test binary was handed is
// refused, however deep, and a directory merely NAMED like it is not — which is
// the whole reason [Contains] compares path elements and not prefixes.
func TestTheWholeInheritedRootIsRefusedAndNothingBeside(t *testing.T) {
	restore := inherited
	t.Cleanup(func() { inherited = restore })
	pretend := filepath.Join(t.TempDir(), "state")
	inherited = pretend

	t.Setenv(EnvVar, pretend)
	if got := Dir(); got != quarantine {
		t.Errorf("the inherited root resolved to %q", got)
	}
	t.Setenv(EnvVar, filepath.Join(pretend, "deeper", "still"))
	if got := Dir(); got != quarantine {
		t.Errorf("a directory deep inside the inherited root resolved to %q", got)
	}
	t.Setenv(EnvVar, pretend+"-2")
	if got, want := Dir(), pretend+"-2"; got != want {
		t.Errorf("a sibling of the inherited root was mistaken for a child of it: got %q, want %q", got, want)
	}
}

// TestInheritedDirIsTheRootTheProcessStartedWith pins the one door out. The
// guards that count files under the person's real journal trees, and the e2e
// harness that copies their provider key, both need the ungated answer, and a
// gate with no way through would have turned those into silent no-ops.
func TestInheritedDirIsTheRootTheProcessStartedWith(t *testing.T) {
	t.Setenv(EnvVar, t.TempDir())
	if got, want := InheritedDir(), inherited; got != want {
		t.Errorf("the inherited root moved with the environment: got %q, want %q", got, want)
	}
}

// TestOutsideATestBinaryNothingChanges pins the half that cannot be observed
// from inside one: the product resolves its state root exactly as it always
// has, and the gate is one bool read on a path taken by every caller.
func TestOutsideATestBinaryNothingChanges(t *testing.T) {
	gate, root := underTest, inherited
	t.Cleanup(func() { underTest, inherited = gate, root })
	underTest = false

	login := t.TempDir()
	setTestLogin(t, login)
	t.Setenv(EnvVar, "")
	inherited = DefaultUnder(login)
	if got, want := Dir(), DefaultUnder(login); got != want {
		t.Errorf("the product's state root resolved to %q, want %q", got, want)
	}
	if got, want := Join("config.json"), filepath.Join(login, ".codeaf", "config.json"); got != want {
		t.Errorf("the product's config resolved to %q, want %q", got, want)
	}
	// And a process with no home at all still degrades to a relative directory
	// rather than to an error path no caller was written to handle.
	setTestLogin(t, "")
	if got, want := Dir(), ".codeaf"; got != want {
		t.Errorf("a process with no home resolved to %q, want %q", got, want)
	}
}

// TestTheSweepTakesOnlyStaleThrowawayRoots is what the sweep may remove, asked
// one entry at a time: a day-old throwaway root goes, and everything beside it
// stays — this process's own, a young one, a look-alike with no digits, a plain
// file with the same spelling, and a symlink, whose target must not be touched
// either.
func TestTheSweepTakesOnlyStaleThrowawayRoots(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-25 * time.Hour)
	make := func(name string, mod time.Time) string {
		path := filepath.Join(root, name)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
		return path
	}
	stale := make("codeaf-test-home-123", old)
	young := make("codeaf-test-home-234", time.Now().Add(-time.Hour))
	lookalike := make("codeaf-test-home-abc", old)
	keep := make("codeaf-test-home-345", old)
	file := filepath.Join(root, "codeaf-test-home-456")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	// The symlink's target sits outside the swept root, so a sweep that followed
	// it would delete something that was never named like a throwaway root.
	outside := t.TempDir()
	target := filepath.Join(outside, "state")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "codeaf-test-home-789")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(link, old, old); err != nil {
		t.Fatal(err)
	}

	sweepQuarantines(root, keep, time.Now())

	for path, want := range map[string]bool{
		stale:     false,
		young:     true,
		lookalike: true,
		keep:      true,
		file:      true,
		link:      true,
		target:    true,
	} {
		if _, err := os.Lstat(path); (err == nil) != want {
			t.Errorf("%s: exists=%v, want %v (err: %v)", path, err == nil, want, err)
		}
	}
}
