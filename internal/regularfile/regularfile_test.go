//go:build unix

package regularfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Cases shared by every hand's test: a pipe, a link to a device that never
// ends, a link to the terminal device.
func TestOpenRefusesWhatIsNotAnOrdinaryFile(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "notes.md")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("no mkfifo:", err)
	}
	zero := filepath.Join(dir, "zero.md")
	if err := os.Symlink("/dev/zero", zero); err != nil {
		t.Fatal(err)
	}
	tty := filepath.Join(dir, "tty.md")
	if err := os.Symlink("/dev/tty", tty); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{fifo: "a pipe", zero: "a device", tty: "a device"} {
		done := make(chan error, 1)
		go func() { _, err := ReadHead(name, 16); done <- err }()
		select {
		case err := <-done:
			if !errors.Is(err, ErrNotRegular) {
				t.Fatalf("%s: err = %v, want ErrNotRegular", name, err)
			}
			if got := Refusal("x.md", err); got != "x.md is not a regular file ("+want+"), so it was not read" {
				t.Errorf("%s: refusal = %q", name, got)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: blocked", name)
		}
	}
}

func TestReadHeadReadsAnOrdinaryFileAndALinkToOneWithinTheBound(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.md")
	if err := os.WriteFile(real, []byte("# hi there"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{real, link} {
		data, err := ReadHead(p, 4)
		if err != nil || string(data) != "# hi" {
			t.Errorf("%s: %q, %v", p, data, err)
		}
	}
	if Refusal("x", os.ErrNotExist) != "" {
		t.Error("a missing file is not a refusal")
	}
}

// The law: the worker's read doors open a model-supplied path only through
// this package.
func TestWorkerReadDoorsOpenOnlyThroughRegularfile(t *testing.T) {
	for _, f := range []string{"../exec/bare/tools.go", "../session/tools_sense.go", "../session/tools_doc.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if strings.Contains(line, "os.Open(") || strings.Contains(line, "os.ReadFile(") {
				t.Errorf("%s:%d opens a path outside regularfile: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
