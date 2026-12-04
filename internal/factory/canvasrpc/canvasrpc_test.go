package canvasrpc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The root is kept as canvas-core reads a working directory, its real path,
// even while its last folders are not made yet (a server's first start).
func TestRootIsItsRealPath(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here")
	}
	want, _ := filepath.EvalSymlinks(real)
	if got := New("canvas", filepath.Join(link, "canvases")).Root; got != filepath.Join(want, "canvases") {
		t.Fatalf("root = %q, want %q", got, filepath.Join(want, "canvases"))
	}
	if got := New("canvas", filepath.Join(link, "a", "b")).Root; got != filepath.Join(want, "a", "b") {
		t.Fatalf("an unmade root = %q", got)
	}
}

// A COMMAND RUN FOR A PERSON NAMES THAT PERSON TO THE CANVAS PROGRAM, in its
// environment and not among its words, and a command run for nobody names
// nobody. The program is a stand-in that answers what it was told.
func TestACommandRunForAPersonNamesThemInTheEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in canvas program is a shell script")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "canvas")
	script := "#!/bin/sh\nprintf '{\"viewer\":\"%s\",\"agent\":\"%s\",\"args\":\"%s\"}' \"$" + ViewerEnv + "\" \"$CODEAF_AGENT_DID\" \"$*\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	side := New(bin, filepath.Join(dir, "canvases"))
	told := func(raw json.RawMessage, err error) (out struct{ Viewer, Agent, Args string }) {
		t.Helper()
		if err != nil || json.Unmarshal(raw, &out) != nil {
			t.Fatalf("the command answered %s, %v", raw, err)
		}
		return out
	}
	for _, viewer := range []string{"person:mia", ""} {
		got := told(side.CommandAs(context.Background(), "cv_abcdefghijkl", viewer, []string{"marks", "cv_abcdefghijkl"}, dir, nil))
		if got.Viewer != viewer || got.Agent != AgentActor || got.Args != "--root "+side.Root+" marks cv_abcdefghijkl" {
			t.Fatalf("run for %q, the program was told %+v", viewer, got)
		}
	}
	if got := told(side.Command(context.Background(), "cv_abcdefghijkl", []string{"show", "cv_abcdefghijkl"}, dir, nil)); got.Viewer != "" {
		t.Fatalf("a command run for nobody named %q", got.Viewer)
	}
}
