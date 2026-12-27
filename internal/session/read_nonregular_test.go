//go:build unix

package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReadDocumentAndSniffRefuseAPipeAndDeviceLinksAtOnce(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "notes.md"), 0o600); err != nil {
		t.Skip("no mkfifo:", err)
	}
	os.Symlink("/dev/zero", filepath.Join(dir, "zero.md"))
	os.Symlink("/dev/tty", filepath.Join(dir, "tty.md"))
	os.Symlink("/dev/zero", filepath.Join(dir, "zero.pdf"))
	os.WriteFile(filepath.Join(dir, "real.md"), []byte("# hi"), 0o600)

	for name, kind := range map[string]string{"notes.md": "a pipe", "zero.md": "a device", "tty.md": "a device", "zero.pdf": "a device"} {
		start := time.Now()
		_, err := ReadDocument(context.Background(), DocumentRead{Path: name, Workspace: dir})
		want := name + " is not a regular file (" + kind + "), so it was not read"
		if err == nil || err.Error() != want {
			t.Errorf("%s: err = %v, want %q", name, err, want)
		}
		if time.Since(start) > 100*time.Millisecond {
			t.Errorf("%s: took %v", name, time.Since(start))
		}
		if sniffSense(filepath.Join(dir, name)).kind != 0 && !strings.HasSuffix(name, ".pdf") {
			t.Errorf("%s: sniffSense claimed a non-regular file", name)
		}
	}
	// readSenseFile words the same refusal for the media hands.
	if _, _, refusal := readSenseFile(filepath.Join(dir, "zero.md"), "zero.md", "image", 1<<20); !strings.Contains(refusal, "is not a regular file (a device)") {
		t.Errorf("readSenseFile refusal = %q", refusal)
	}
	// An ordinary file still reaches the plain-text guidance.
	if _, err := ReadDocument(context.Background(), DocumentRead{Path: "real.md", Workspace: dir}); err == nil || !strings.Contains(err.Error(), "plain read") {
		t.Errorf("real.md: err = %v", err)
	}
}
