package canvasrpc

import (
	"os"
	"path/filepath"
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
