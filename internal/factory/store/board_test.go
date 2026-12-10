package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestSharedBoardBuildsOncePerVersion(t *testing.T) {
	st := open(t)
	for range 24 {
		if _, err := st.Create(factory.Item{Kind: factory.KindIssue, Title: "before", PolicyGroup: "ws_one"}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := st.SharedBoard()
	if err != nil {
		t.Fatal(err)
	}
	reads, builds := st.Reads(), st.BoardBuilds()
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			for range 3 {
				b, err := st.SharedBoard()
				if err != nil || b != first {
					t.Errorf("unchanged board = %p, %v; want %p", b, err, first)
				}
			}
		})
	}
	wg.Wait()
	if st.Reads() != reads || st.BoardBuilds() != builds {
		t.Fatalf("unchanged floor: reads +%d, builds +%d", st.Reads()-reads, st.BoardBuilds()-builds)
	}
	want, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Items, want) {
		t.Fatal("shared board differs from List")
	}
	id := first.Items[0].ID
	if err := st.Update(id, func(it *factory.Item) error { it.Title = "after"; return nil }); err != nil {
		t.Fatal(err)
	}
	next, err := st.SharedBoard()
	if err != nil {
		t.Fatal(err)
	}
	if next == first || next.ByID[id].Title != "after" || first.ByID[id].Title != "before" || st.BoardBuilds() != builds+1 {
		t.Fatal("one edit did not publish exactly one immutable board")
	}
	if len(next.ByPolicyGroup["ws_one"]) != 24 {
		t.Fatal("policy-group index lost jobs")
	}
	copies, _ := st.List()
	copies[0].Title = "private"
	if next.Items[0].Title != "after" {
		t.Fatal("List changed the board")
	}
	if err := os.Remove(st.ItemPath(id)); err != nil {
		t.Fatal(err)
	}
	gone, _ := st.SharedBoard()
	if len(gone.Items) != 23 {
		t.Fatal("removed job retained")
	}
}

func TestSharedBoardRetentionExpiresWithoutFileChange(t *testing.T) {
	st := open(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	st.clock = func() time.Time { return now }
	days, bytes := 1, 100
	st.SetOutputPolicy(func() (int, int) { return days, bytes })
	_, err := st.Create(factory.Item{Kind: factory.KindIssue, Stream: &factory.Stream{Log: []factory.LogLine{{At: now, Text: "old"}}}})
	if err != nil {
		t.Fatal(err)
	}
	first, _ := st.SharedBoard()
	now = now.Add(24*time.Hour + time.Nanosecond)
	next, _ := st.SharedBoard()
	if len(first.Items[0].Stream.Log) != 1 || len(next.Items[0].Stream.Log) != 0 {
		t.Fatal("time-only retention failed or mutated old board")
	}
	days, bytes = 0, 0
	restored, _ := st.SharedBoard()
	if len(restored.Items[0].Stream.Log) != 1 {
		t.Fatal("retention policy change lost raw output")
	}
}

func TestSharedBoardRefreshesDiskRetentionAndFloorSignature(t *testing.T) {
	st := open(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	st.clock = func() time.Time { return now }

	if _, err := st.Create(factory.Item{Stream: &factory.Stream{Log: []factory.LogLine{{At: now.Add(-36 * time.Hour), Text: "older"}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ChangeRunnerSettings(func(s *RunnerSettings) error { s.KeepOutputDays = 1; return nil }); err != nil {
		t.Fatal(err)
	}
	first, err := st.SharedBoard()
	if err != nil {
		t.Fatal(err)
	}
	sig, reads := st.FloorSignature(), st.board.retentionReads.Load()
	for range 8 {
		if _, err := st.SharedBoard(); err != nil {
			t.Fatal(err)
		}
		if st.FloorSignature() != sig {
			t.Fatal("unchanged signature rebuilt")
		}
	}
	if st.board.retentionReads.Load() != reads {
		t.Fatal("unchanged board reread retention file")
	}
	if _, err := st.ChangeRunnerSettings(func(s *RunnerSettings) error { s.KeepOutputDays = 2; return nil }); err != nil {
		t.Fatal(err)
	}
	next, err := st.SharedBoard()
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items[0].Stream.Log) != 0 || len(next.Items[0].Stream.Log) != 1 || st.FloorSignature() == sig {
		t.Fatal("disk policy did not refresh board and signature")
	}
}

func BenchmarkSharedBoardLoggedFloor(b *testing.B) {
	st, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	if _, err := st.ChangeRunnerSettings(func(*RunnerSettings) error { return nil }); err != nil {
		b.Fatal(err)
	}
	for range 200 {
		if _, err := st.Create(factory.Item{Title: "job", Stream: &factory.Stream{Log: []factory.LogLine{{Text: "output"}}}}); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := st.SharedBoard(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		board, err := st.SharedBoard()
		if err != nil || len(board.Items) != 200 {
			b.Fatalf("board=%v, %v", board, err)
		}
	}
}

func TestSharedBoardHydratesOutsideBoardLock(t *testing.T) {
	st := open(t)
	legacyTierJob(t, st)
	st.SetTierResolver(func(context.Context, factory.Item) (factory.Tier, time.Time, error) {
		if !st.board.mu.TryLock() {
			t.Error("author lookup holds the board cache lock")
		} else {
			st.board.mu.Unlock()
		}
		return factory.TierOwner, time.Time{}, nil
	})
	first, err := st.SharedBoard()
	if err != nil || first.Items[0].Tier != factory.TierOwner {
		t.Fatalf("hydrated board=%+v, %v", first, err)
	}
	next, err := st.SharedBoard()
	if err != nil {
		t.Fatal(err)
	}
	cached, err := st.SharedBoard()
	if err != nil || cached != next {
		t.Fatal("resolved author's board did not become reusable")
	}
}

func TestSharedBoardRevisionsReuseValidatedEnvelope(t *testing.T) {
	st := open(t)
	job, err := st.Create(factory.Item{Title: "before"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SharedBoard(); err != nil {
		t.Fatal(err)
	}
	reads := st.JobFileReads()
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			rev, err := st.Revision(job.ID)
			if err != nil || rev != 1 {
				t.Errorf("revision=%d, %v", rev, err)
			}
		})
	}
	wg.Wait()
	if st.JobFileReads() != reads {
		t.Fatal("unchanged revision reread the JSON document")
	}
	if err := st.Update(job.ID, func(it *factory.Item) error { it.Title = "after"; return nil }); err != nil {
		t.Fatal(err)
	}
	if rev, err := st.Revision(job.ID); err != nil || rev != 2 {
		t.Fatalf("updated revision=%d, %v", rev, err)
	}
	if err := os.WriteFile(st.ItemPath(job.ID), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Revision(job.ID); err == nil {
		t.Fatal("malformed replacement reused old revision")
	}
}

func TestSharedBoardSeesEqualSizeReplacementAndAround(t *testing.T) {
	st := open(t)
	job, err := st.Create(factory.Item{Title: "before"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := st.SharedBoard()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(st.ItemPath(job.ID))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(st.ItemPath(job.ID))
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte("before"), []byte("after!"), 1)
	path := filepath.Join(st.Root(), "replacement")
	if err := os.WriteFile(path, raw, info.Mode()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, st.ItemPath(job.ID)); err != nil {
		t.Fatal(err)
	}
	next, err := st.SharedBoard()
	if err != nil || next == first || next.Items[0].Title != "after!" {
		t.Fatal("equal-size atomic replacement was not observed")
	}
	if err := st.SetRepos([]string{"acme/api"}); err != nil {
		t.Fatal(err)
	}
	around, err := st.SharedBoard()
	if err != nil || around == next {
		t.Fatal("surrounding repository change retained old board")
	}
	if first.Items[0].Title != "before" {
		t.Fatal("replacement changed an earlier reading")
	}
}
