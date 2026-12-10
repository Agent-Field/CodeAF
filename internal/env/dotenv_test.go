package env

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLoadDotEnvFillsOnlyWhatTheShellLeftUnset pins the one rule the whole
// loader exists for: a variable the operating system already provided —
// exported, or present-and-empty — is never overwritten by a file, while a
// name nobody answered for is filled. Values are asserted here because this
// is a test; the loader itself returns only names, and no error it produces
// ever carries a value (see TestLoadDotEnvNeverLeaksAValueIntoItsAnswer).
func TestLoadDotEnvFillsOnlyWhatTheShellLeftUnset(t *testing.T) {
	t.Setenv("CODEAF_TEST_OS_KEPT", "from-the-shell")
	t.Setenv("CODEAF_TEST_OS_EMPTY", "")
	for _, name := range []string{"CODEAF_TEST_FROM_FILE", "CODEAF_TEST_QUOTED", "CODEAF_TEST_EXPORTED"} {
		if _, present := os.LookupEnv(name); present {
			t.Fatalf("%s leaked in from the environment; unset it to run this test", name)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	body := strings.Join([]string{
		"# a comment line",
		"",
		"CODEAF_TEST_FROM_FILE=from-the-file",
		"CODEAF_TEST_OS_KEPT=from-the-file-must-not-win",
		"CODEAF_TEST_OS_EMPTY=from-the-file-must-not-win-either",
		"export CODEAF_TEST_EXPORTED=exported-value",
		"CODEAF_TEST_QUOTED=\"quoted value # not a comment\"",
		"CODEAF_TEST_BARE=bare value # trailing comment",
		"this line has no equals and must be skipped",
		"BAD NAME=also skipped",
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	set, skipped := LoadDotEnv(path)
	if skipped != "" {
		t.Fatalf("skipped = %q, want the file read", skipped)
	}
	want := map[string]bool{
		"CODEAF_TEST_FROM_FILE": true, "CODEAF_TEST_EXPORTED": true,
		"CODEAF_TEST_QUOTED": true, "CODEAF_TEST_BARE": true,
	}
	got := map[string]bool{}
	for _, name := range set {
		got[name] = true
		if strings.Contains(name, "OS_KEPT") || strings.Contains(name, "OS_EMPTY") {
			t.Errorf("loaded %s, which the shell had already answered for", name)
		}
	}
	for name := range want {
		if !got[name] {
			t.Errorf("%s was not set; set list = %v", name, set)
		}
	}
	if os.Getenv("CODEAF_TEST_OS_KEPT") != "from-the-shell" {
		t.Error("an OS-provided value was overwritten by the file")
	}
	if value, present := os.LookupEnv("CODEAF_TEST_OS_EMPTY"); !present || value != "" {
		t.Errorf("present-and-empty OS value became %q (present=%v), want untouched empty", value, present)
	}
	if os.Getenv("CODEAF_TEST_FROM_FILE") != "from-the-file" {
		t.Error("an unset name was not filled from the file")
	}
	if os.Getenv("CODEAF_TEST_QUOTED") != "quoted value # not a comment" {
		t.Errorf("quoted = %q, want the hash kept inside quotes", os.Getenv("CODEAF_TEST_QUOTED"))
	}
	if os.Getenv("CODEAF_TEST_BARE") != "bare value" {
		t.Errorf("bare = %q, want the trailing comment cut", os.Getenv("CODEAF_TEST_BARE"))
	}
	if _, present := os.LookupEnv("BAD NAME"); present {
		t.Error("a malformed name was set")
	}
	// One read per process: a second call for the same path is a no-op even
	// if the file changed underneath, which is the startup contract.
	again, _ := LoadDotEnv(path)
	if len(again) != 0 {
		t.Errorf("second read set %v, want nothing (one read per process)", again)
	}
}

// TestLoadDotEnvNeverLeaksAValueIntoItsAnswer pins the security half: the
// only strings the loader hands back are names and the skipped path. A
// secret sitting on a malformed line or in a file that cannot be read must
// not appear in either.
func TestLoadDotEnvNeverLeaksAValueIntoItsAnswer(t *testing.T) {
	const secret = "kn-test-secret-that-must-never-appear"
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	body := "KENARI_API_KEY=" + secret + "\nNOT A VALID LINE " + secret + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	set, skipped := LoadDotEnv(path)
	for _, name := range set {
		if strings.Contains(name, secret) {
			t.Fatal("a loaded name carries the secret")
		}
		if strings.Contains(skipped, secret) {
			t.Fatal("the skipped answer carries the secret")
		}
	}
	if _, present := os.LookupEnv("KENARI_API_KEY"); !present {
		t.Fatal("the valid line was not loaded beside the malformed one")
	}
	if _, skipped := LoadDotEnv(filepath.Join(dir, "missing.env")); skipped != "" {
		t.Errorf("skipped = %q for an absent file, want silence: no .env in a folder is the ordinary case, not a failure", skipped)
	} else if strings.Contains(skipped, secret) {
		t.Fatal("the absent-file answer carries the secret")
	}
}
