//go:build unix

package furrowbin

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestMalformedCellsMarkersAreMisses(t *testing.T) {
	for _, kind := range []string{"FIFO", "symlink", "directory", "oversized", "wrong owner"} {
		t.Run(kind, func(t *testing.T) {
			program, log := fakeEngine(t, "", true)
			if !cellsAnswer(t, program, "") {
				t.Fatal("could not earn a YES for the fixture")
			}
			markers, err := filepath.Glob(filepath.Join(filepath.Dir(program), "cells-*.ok"))
			if err != nil || len(markers) != 1 {
				t.Fatalf("want one marker, got %v, %v", markers, err)
			}
			path := markers[0]
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "FIFO":
				err = unix.Mkfifo(path, 0o600)
			case "symlink":
				target := filepath.Join(t.TempDir(), "valid-marker")
				if err := os.WriteFile(target, body, 0o600); err != nil {
					t.Fatal(err)
				}
				err = os.Symlink(target, path)
			case "directory":
				err = os.Mkdir(path, 0o700)
			case "oversized":
				err = os.WriteFile(path, append(body, make([]byte, 1<<20)...), 0o600)
			case "wrong owner":
				if err := os.WriteFile(path, body, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chown(path, wrongCellsMarkerUID(), -1); err != nil {
					t.Skipf("cannot change file owner on this machine: %v", err)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if !cellsAnswer(t, program, "") {
				t.Fatalf("%s marker refused a capable engine", kind)
			}
			if got, want := questions(t, log), slices.Concat(baseQuestions, baseQuestions); !slices.Equal(got, want) {
				t.Fatalf("%s marker was trusted: questions = %q, want %q", kind, got, want)
			}
		})
	}
}

func wrongCellsMarkerUID() int {
	if os.Geteuid() == 0 {
		return 1
	}
	return 0
}

type cellsMarkerFileInfo struct {
	os.FileInfo
	stat syscall.Stat_t
}

func (f cellsMarkerFileInfo) Sys() any { return &f.stat }

// The ownership check also runs on machines where the test cannot chown a file.
func TestCellsMarkerRejectsWrongOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "marker")
	const stamp = "a valid stamp"
	if err := os.WriteFile(path, []byte(stamp), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !validCellsMarker(info, len(stamp)) {
		t.Fatal("a correctly sized marker owned by this user was refused")
	}
	other := cellsMarkerFileInfo{FileInfo: info, stat: *info.Sys().(*syscall.Stat_t)}
	other.stat.Uid = uint32(wrongCellsMarkerUID())
	if validCellsMarker(other, len(stamp)) {
		t.Fatal("a correctly sized marker owned by another user was trusted")
	}
}
