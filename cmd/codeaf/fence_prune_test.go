package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/diskspace"
)

// fenceStateJob makes a job folder named name under dir with its tmp folder
// last used at when, the way a finished job leaves it behind.
func fenceStateJob(t *testing.T, dir, name string, when time.Time) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Join(path, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(path, "tmp"), when, when); err != nil {
		t.Fatal(err)
	}
	return path
}

// healthyDisk answers a filesystem that always has room.
func healthyDisk(string) (diskspace.Usage, error) {
	return diskspace.Usage{FreeBytes: 50, TotalBytes: 100}, nil
}

// lowDisk answers a filesystem whose free share is 10% while three or more
// job folders are left, 20% with two, 35% with one and 50% with none, so a
// third of the disk is free once only one is left.
func lowDisk(dir string) (diskspace.Usage, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return diskspace.Usage{}, err
	}
	free := map[int]uint64{0: 50, 1: 35, 2: 20}[len(entries)]
	if len(entries) >= 3 {
		free = 10
	}
	return diskspace.Usage{FreeBytes: free, TotalBytes: 100}, nil
}

func fenceStateLeft(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// fenceStateWant fails unless exactly the named folders are left in dir.
func fenceStateWant(t *testing.T, dir string, want ...string) {
	t.Helper()
	got := fenceStateLeft(t, dir)
	if len(got) != len(want) {
		t.Fatalf("%v left, want %v", got, want)
	}
	for _, name := range want {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%v left, want %v: %v", got, want, err)
		}
	}
}

// The age rule is unchanged: a folder last used before the cutoff goes, a
// newer one stays, and a healthy disk removes nothing more.
func TestPruneFenceStateKeepsTheAgeRule(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := fenceStateJob(t, dir, "old", now.Add(-fenceStateMaxAge-time.Hour))
	fenceStateJob(t, dir, "fresh", now.Add(-time.Hour))
	pruneFenceStateAt(dir, fenceStateMaxAge, now, healthyDisk)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("the old folder is still there (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "fresh")); err != nil {
		t.Fatalf("the fresh folder went: %v", err)
	}
}

// A disk running low gives up its least recently used job folders first and
// stops as soon as a third of it is free: the oldest two go, which leaves the
// free share at 35%, and the newest stays.
func TestPruneFenceStateLowDiskTakesTheOldestFirst(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	fenceStateJob(t, dir, "three-days", now.Add(-72*time.Hour))
	fenceStateJob(t, dir, "two-days", now.Add(-48*time.Hour))
	fenceStateJob(t, dir, "one-day", now.Add(-24*time.Hour))
	pruneFenceStateAt(dir, fenceStateMaxAge, now, lowDisk)
	fenceStateWant(t, dir, "one-day")
}

// No job folder used within the busy window is removed, however low the disk
// is, because it may belong to a job still running. Here the older folder is
// removed and the disk stays below the goal, yet the busy one is spared.
func TestPruneFenceStateLowDiskSparesTheBusy(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	fenceStateJob(t, dir, "busy", now.Add(-time.Hour))
	fenceStateJob(t, dir, "old-enough", now.Add(-fenceStateBusyWindow-time.Hour))
	pruneFenceStateAt(dir, fenceStateMaxAge, now, func(string) (diskspace.Usage, error) {
		return diskspace.Usage{FreeBytes: 5, TotalBytes: 100}, nil
	})
	fenceStateWant(t, dir, "busy")
}

// A folder just outside the busy window is a candidate, and one just inside
// it is not: the window is measured against the clock the prune was given.
func TestPruneFenceStateBusyWindowEdge(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	fenceStateJob(t, dir, "just-inside", now.Add(-fenceStateBusyWindow+time.Minute))
	fenceStateJob(t, dir, "just-outside", now.Add(-fenceStateBusyWindow-time.Minute))
	pruneFenceStateAt(dir, fenceStateMaxAge, now, func(string) (diskspace.Usage, error) {
		return diskspace.Usage{FreeBytes: 5, TotalBytes: 100}, nil
	})
	fenceStateWant(t, dir, "just-inside")
}

// When the disk is not low, nothing beyond the age rule is removed even
// though every folder is old enough to be a candidate.
func TestPruneFenceStateLeavesFoldersWhenDiskHasRoom(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	fenceStateJob(t, dir, "three-days", now.Add(-72*time.Hour))
	fenceStateJob(t, dir, "two-days", now.Add(-48*time.Hour))
	pruneFenceStateAt(dir, fenceStateMaxAge, now, healthyDisk)
	fenceStateWant(t, dir, "three-days", "two-days")
}

// A folder with no tmp of its own is aged by the folder itself, as before.
func TestPruneFenceStateAgesAFolderByItselfWithoutTmp(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := filepath.Join(dir, "no-tmp")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(old, now.Add(-fenceStateMaxAge-time.Hour), now.Add(-fenceStateMaxAge-time.Hour)); err != nil {
		t.Fatal(err)
	}
	pruneFenceStateAt(dir, fenceStateMaxAge, now, healthyDisk)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("the old folder without tmp is still there (%v)", err)
	}
}

// A disk reading that fails leaves every folder newer than the age rule's
// cutoff in place.
func TestPruneFenceStateLowDiskStopsWhenDiskCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	fenceStateJob(t, dir, "two-days", now.Add(-48*time.Hour))
	fenceStateJob(t, dir, "one-day", now.Add(-24*time.Hour))
	pruneFenceStateAt(dir, fenceStateMaxAge, now, func(string) (diskspace.Usage, error) {
		return diskspace.Usage{}, errors.New("disk not known")
	})
	fenceStateWant(t, dir, "two-days", "one-day")
}

// A read-only folder inside a job, like a Go module cache written without
// -modcacherw, is still removed.
func TestPruneFenceStateRemovesReadOnlyFolders(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := fenceStateJob(t, dir, "old", now.Add(-fenceStateMaxAge-time.Hour))
	cache := filepath.Join(old, "cache", "mod")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cache, 0o500); err != nil {
		t.Fatal(err)
	}
	pruneFenceStateAt(dir, fenceStateMaxAge, now, healthyDisk)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("the old folder is still there (%v)", err)
	}
}

// Both rules in one pass: the age rule takes the fourteen-day folder
// first, and the low disk then works over what is left, oldest first, until a
// third is free. Three survive the age rule, the disk reads 10%, and it stops
// at 35% with the newest one alone.
func TestPruneFenceStateAgeRuleRunsBeforeTheLowDiskRule(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	fenceStateJob(t, dir, "aged-out", now.Add(-fenceStateMaxAge-time.Hour))
	fenceStateJob(t, dir, "three-days", now.Add(-72*time.Hour))
	fenceStateJob(t, dir, "two-days", now.Add(-48*time.Hour))
	fenceStateJob(t, dir, "one-day", now.Add(-24*time.Hour))
	pruneFenceStateAt(dir, fenceStateMaxAge, now, lowDisk)
	fenceStateWant(t, dir, "one-day")
}

// When the disk cannot be read again after a removal, the prune stops there
// rather than keep removing against a stale figure: one folder goes, not all.
func TestPruneFenceStateStopsWhenTheRereadFails(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	fenceStateJob(t, dir, "three-days", now.Add(-72*time.Hour))
	fenceStateJob(t, dir, "two-days", now.Add(-48*time.Hour))
	fenceStateJob(t, dir, "one-day", now.Add(-24*time.Hour))
	reads := 0
	pruneFenceStateAt(dir, fenceStateMaxAge, now, func(string) (diskspace.Usage, error) {
		reads++
		if reads > 1 {
			return diskspace.Usage{}, errors.New("disk went away")
		}
		return diskspace.Usage{FreeBytes: 5, TotalBytes: 100}, nil
	})
	fenceStateWant(t, dir, "two-days", "one-day")
}

// A disk a quarter free is low enough to worry about but not low enough to
// remove anything for: the low disk rule starts under a fifth free.
func TestPruneFenceStateLowDiskRuleStartsUnderAFifth(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	fenceStateJob(t, dir, "three-days", now.Add(-72*time.Hour))
	fenceStateJob(t, dir, "two-days", now.Add(-48*time.Hour))
	pruneFenceStateAt(dir, fenceStateMaxAge, now, func(string) (diskspace.Usage, error) {
		return diskspace.Usage{FreeBytes: 25, TotalBytes: 100}, nil
	})
	fenceStateWant(t, dir, "three-days", "two-days")
}

// A large disk is low only when it is nearly full: 100 GB free of 1 TB is a
// tenth, under a fifth, but far above the 20 GB cap, so nothing goes; 10 GB
// free is under the cap, and the oldest folder goes.
func TestPruneFenceStateLargeDiskIsLowOnlyNearlyFull(t *testing.T) {
	for _, tc := range []struct {
		free uint64
		gone bool
	}{{100 << 30, false}, {10 << 30, true}} {
		dir := t.TempDir()
		now := time.Now()
		old := filepath.Join(dir, "old")
		if err := os.MkdirAll(filepath.Join(old, "tmp"), 0o700); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-48 * time.Hour)
		if err := os.Chtimes(filepath.Join(old, "tmp"), at, at); err != nil {
			t.Fatal(err)
		}
		reads := 0
		pruneFenceStateAt(dir, fenceStateMaxAge, now, func(string) (diskspace.Usage, error) {
			reads++
			if reads > 1 {
				return diskspace.Usage{FreeBytes: 40 << 30, TotalBytes: 1 << 40}, nil
			}
			return diskspace.Usage{FreeBytes: tc.free, TotalBytes: 1 << 40}, nil
		})
		_, err := os.Stat(old)
		if gone := os.IsNotExist(err); gone != tc.gone {
			t.Fatalf("free %d GB: folder removed = %v, want %v", tc.free>>30, gone, tc.gone)
		}
	}
}
