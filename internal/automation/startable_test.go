package automation

import (
	"os"
	"path/filepath"
	"testing"
)

// A TEST BINARY NEVER STARTS ITSELF AS A CLOCK, WHATEVER IT IS CALLED. A
// test binary compiled under another name (`go test -c -o suite`) passed the
// name check, so a test that opened a window started `suite clock`, detached:
// the test binary, handed an argument it ignores, ran its whole suite in the
// background with no deadline, opened windows of its own and started more.
// One machine held 452 of them and about 100 GB. Startable now refuses the
// running test binary under any name, and still judges another binary by its
// name, so a test can ask about a codeaf it built.
func TestATestBinaryUnderAnotherNameIsNotAClock(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(t.TempDir(), "suite")
	if err := os.Symlink(self, renamed); err != nil {
		t.Skipf("no symlink here: %v", err)
	}
	if Startable(renamed) {
		t.Fatalf("this test binary, called %q, may start a clock", filepath.Base(renamed))
	}
	if !Startable(filepath.Join(t.TempDir(), "codeaf")) {
		t.Fatal("a built codeaf is no longer judged startable by a test")
	}
}
