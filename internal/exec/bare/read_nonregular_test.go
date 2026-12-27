//go:build unix

package bare

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReadRefusesAPipeAndDeviceLinksAtOnce(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "notes.txt"), 0o600); err != nil {
		t.Skip("no mkfifo:", err)
	}
	os.Symlink("/dev/zero", filepath.Join(dir, "zero.txt"))
	os.Symlink("/dev/tty", filepath.Join(dir, "tty.txt"))
	os.WriteFile(filepath.Join(dir, "real.txt"), []byte("hello"), 0o600)
	os.Symlink("real.txt", filepath.Join(dir, "link.txt"))

	for name, want := range map[string]string{
		"notes.txt": "notes.txt is not a regular file (a pipe), so it was not read",
		"zero.txt":  "zero.txt is not a regular file (a device), so it was not read",
		"tty.txt":   "tty.txt is not a regular file (a device), so it was not read",
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		start := time.Now()
		out, isErr, _ := ReadTool(dir, 0).Execute(ctx, json.RawMessage(`{"path":"`+name+`"}`))
		cancel()
		if !isErr || out != want {
			t.Errorf("%s: got (%q, %v), want %q", name, out, isErr, want)
		}
		if time.Since(start) > 500*time.Millisecond {
			t.Errorf("%s: took %v", name, time.Since(start))
		}
	}
	for _, name := range []string{"real.txt", "link.txt"} {
		out, isErr, _ := ReadTool(dir, 0).Execute(context.Background(), json.RawMessage(`{"path":"`+name+`"}`))
		if isErr || !strings.Contains(out, "hello") {
			t.Errorf("%s: got (%q, %v)", name, out, isErr)
		}
	}
}
