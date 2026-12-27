package regularfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReadWholeRefusesAnOversizedFileWithoutReturningAHead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(path, []byte("whole file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadWhole(path, 5); data != nil || !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized file returned %q, %v", data, err)
	}
	if data, err := ReadWhole(path, 10); err != nil || string(data) != "whole file" {
		t.Fatalf("whole file returned %q, %v", data, err)
	}
}
