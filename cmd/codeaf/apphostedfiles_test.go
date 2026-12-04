package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestFailedSessionDownloadKeepsPreviousFile(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "workspace.zip")
	if err := os.WriteFile(destination, []byte("previous"), 0o600); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("session permission expired")
	err := writeSelectedSessionFile(destination, func(dst io.Writer) error {
		if _, err := io.WriteString(dst, "part of the archive"); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("download error = %v, want %v", err, failed)
	}
	content, err := os.ReadFile(destination)
	if err != nil || string(content) != "previous" {
		t.Fatalf("previous file = %q, %v", content, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary download survived: %v, %v", entries, err)
	}
}
