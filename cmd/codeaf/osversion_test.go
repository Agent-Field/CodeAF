package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOSReleasePrettyName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(path, []byte("NAME=Ubuntu\nPRETTY_NAME=\"Ubuntu 24.04 LTS\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := osReleasePretty(path); got != "Ubuntu 24.04 LTS" {
		t.Fatalf("pretty = %q", got)
	}
	if got := osReleasePretty(filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Fatalf("made up a release: %q", got)
	}
}
