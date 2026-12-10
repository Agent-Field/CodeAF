package lease

import (
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestLiveReadsWithoutExclusiveLocksAndReapsOnce(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	d, err := Open(st, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	held := Lease{Job: 1, Worker: "worker", Handle: "sam", ExpiresAt: now.Add(time.Minute)}
	if err := d.write(document{Leases: []Lease{held}}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			live, err := d.Live()
			if err != nil || len(live) != 1 {
				t.Errorf("Live = %v, %v", live, err)
				return
			}
			live[0].Handle = "changed"
		}()
	}
	wg.Wait()
	if got := d.exclusiveLocks.Load(); got != 0 {
		t.Fatalf("unchanged Live took %d exclusive locks; want zero", got)
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if got := d.liveFile.parses.Load(); got != 1 {
			t.Fatalf("unchanged Live parsed %d times; want one", got)
		}
	}
	writes := 0
	d.persist = func(path string, data []byte) error { writes++; return writeAtomic(path, data) }
	now = held.ExpiresAt
	if live, err := d.LiveReadOnly(); err != nil || len(live) != 0 {
		t.Fatalf("read-only expired = %v, %v", live, err)
	}
	if writes != 0 {
		t.Fatal("read-only reaped")
	}
	if live, err := d.Live(); err != nil || len(live) != 0 {
		t.Fatalf("reap = %v, %v", live, err)
	}
	if writes != 1 || d.exclusiveLocks.Load() != 1 {
		t.Fatalf("reap writes=%d locks=%d", writes, d.exclusiveLocks.Load())
	}
	if live, err := d.Live(); err != nil || len(live) != 0 {
		t.Fatalf("after reap = %v, %v", live, err)
	}
	if writes != 1 || d.exclusiveLocks.Load() != 1 {
		t.Fatal("reaped twice")
	}
	if err := os.WriteFile(d.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Live(); err == nil {
		t.Fatal("malformed claims reused cached holds")
	}
}

func TestLiveFileCacheRefreshesAndKeepsReadOnlyExpiry(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	d, err := Open(st, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	held := Lease{Job: 1, Worker: "worker", Handle: "sam", HeartbeatAt: now, ExpiresAt: now.Add(time.Minute)}
	save := func() {
		t.Helper()
		if err := d.write(document{Leases: []Lease{held}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		live, err := d.LiveReadOnly()
		if err != nil || len(live) != 1 || live[0].Handle != want {
			t.Fatalf("LiveReadOnly = %v, %v, want %s", live, err, want)
		}
	}
	save()
	check("sam")
	info, err := os.Stat(d.Path())
	if err != nil {
		t.Fatal(err)
	}
	held.Handle = "pat"
	save()
	if err := os.Chtimes(d.Path(), info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	check("pat")
	// An in-place edit with the same length and restored mtime must invalidate too.
	data, err := os.ReadFile(d.Path())
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), `"pat"`, `"kim"`, 1))
	if err := os.WriteFile(d.Path(), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(d.Path(), info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	check("kim")
	if err := os.Remove(d.Path()); err != nil {
		t.Fatal(err)
	}
	if live, err := d.Live(); err != nil || len(live) != 0 {
		t.Fatalf("removed = %v, %v", live, err)
	}
	held.Handle = "sam"
	save()
	check("sam")
	if _, err := st.ChangeRunnerSettings(func(out *store.RunnerSettings) error { out.RunnerTimeoutSeconds = 90; return nil }); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if live, err := d.LiveReadOnly(); err != nil || len(live) != 0 {
		t.Fatalf("read-only must use stored expiry: %v, %v", live, err)
	}
	if live, err := d.Live(); err != nil || len(live) != 1 || !live[0].ExpiresAt.Equal(held.HeartbeatAt.Add(90*time.Second)) {
		t.Fatalf("Live must use current timeout: %v, %v", live, err)
	}
	if _, err := st.ChangeRunnerSettings(func(out *store.RunnerSettings) error { out.RunnerTimeoutSeconds = 30; return nil }); err != nil {
		t.Fatal(err)
	}
	if live, err := d.Live(); err != nil || len(live) != 0 {
		t.Fatalf("shortened timeout did not reap: %v, %v", live, err)
	}
	held.Asleep = true
	held.HeartbeatAt = now
	held.ExpiresAt = now.Add(time.Minute)
	save()
	now = now.Add(AsleepCeiling - time.Second)
	check("sam")
	now = now.Add(time.Second)
	if live, err := d.LiveReadOnly(); err != nil || len(live) != 0 {
		t.Fatalf("asleep ceiling read-only = %v, %v", live, err)
	}
	if live, err := d.Live(); err != nil || len(live) != 0 {
		t.Fatalf("asleep ceiling reap = %v, %v", live, err)
	}
}

func TestLiveFileConcurrentReadersAndReplacement(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	d, err := Open(st, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	held := Lease{Job: 1, Worker: "worker", Handle: "sam", ExpiresAt: now.Add(time.Hour)}
	if err := d.write(document{Leases: []Lease{held}}); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 100 {
				live, err := d.Live()
				if err != nil || len(live) != 1 || (live[0].Handle != "sam" && live[0].Handle != "pat") {
					t.Errorf("Live during replacement = %v, %v", live, err)
					return
				}
				live[0].Handle = "private copy"
			}
		})
	}
	for i := range 20 {
		if i%2 == 0 {
			held.Handle = "pat"
		} else {
			held.Handle = "sam"
		}
		if err := d.write(document{Leases: []Lease{held}}); err != nil {
			t.Error(err)
			break
		}
	}
	group.Wait()
	if d.exclusiveLocks.Load() != 0 {
		t.Fatal("concurrent Live readers took the exclusive desk lock")
	}
}

func TestLiveMissingRootPreservesError(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(st, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(st.Root()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Live(); err == nil {
		t.Fatal("Live accepted a removed factory root")
	}
	if live, err := d.LiveReadOnly(); err != nil || len(live) != 0 {
		t.Fatalf("read-only missing file = %v, %v", live, err)
	}
}
