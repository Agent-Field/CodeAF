package lease_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestUnchangedIdlePullDoesNotDecodeFinishedItems(t *testing.T) {
	f := setup(t)
	for range 200 {
		f.add(t, factory.Item{Title: "finished", State: factory.StateShipped})
	}
	allocs := testing.AllocsPerRun(3, func() {
		if _, err := f.desk.Pull(worker("idle", "sam")); !errors.Is(err, lease.ErrNoJob) {
			t.Fatalf("empty queue: %v", err)
		}
	})
	// The budget allows filesystem metadata reads, but not decoding two
	// hundred unchanged job documents on every empty pull.
	if allocs > 2000 {
		t.Fatalf("unchanged idle pull allocated %.0f objects; want at most 2000", allocs)
	}
	t.Logf("unchanged idle pull: %.0f allocations", allocs)
}

func TestIdlePullSeesAnotherStoresEnqueue(t *testing.T) {
	f := setup(t)
	it := f.add(t, factory.Item{Title: "finished", State: factory.StateShipped, Assignee: "sam"})
	if _, err := f.desk.Pull(worker("idle", "sam")); !errors.Is(err, lease.ErrNoJob) {
		t.Fatalf("empty queue: %v", err)
	}
	other, err := store.Open(f.store.Root())
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Update(it.ID, func(it *factory.Item) error {
		it.State = factory.StateQueued
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	held, err := f.desk.Pull(worker("idle", "sam"))
	if err != nil || held.Job != it.ID {
		t.Fatalf("pull after external enqueue: job %d, %v; want %d", held.Job, err, it.ID)
	}
}

func TestIdlePullRefreshesRepositoryIdentityAfterMetadataChanges(t *testing.T) {
	f := setup(t)
	it := f.add(t, factory.Item{Title: "queued", Repo: "api"})
	w := worker("idle", "sam")
	w.TakesUnassigned = map[string]bool{"acme/api": true}
	if _, err := f.desk.Pull(w); !errors.Is(err, lease.ErrNoJob) {
		t.Fatalf("unresolved repository: %v", err)
	}
	if err := f.store.SetRepos([]string{"acme/api"}); err != nil {
		t.Fatal(err)
	}
	held, err := f.desk.Pull(w)
	if err != nil || held.Job != it.ID {
		t.Fatalf("pull after repository metadata changed: job %d, %v; want %d", held.Job, err, it.ID)
	}
}

func TestConcurrentIdlePullsShareADesk(t *testing.T) {
	f := setup(t)
	f.add(t, factory.Item{Title: "finished", State: factory.StateShipped})
	start := make(chan struct{})
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			<-start
			if _, err := f.desk.Pull(worker("idle", "sam")); !errors.Is(err, lease.ErrNoJob) {
				t.Errorf("empty queue: %v", err)
			}
		})
	}
	close(start)
	group.Wait()
}

func TestIdlePullSeesPreservedMtimeEnqueue(t *testing.T) {
	for _, replace := range []bool{false, true} {
		t.Run(fmt.Sprintf("replace=%t", replace), func(t *testing.T) {
			f := setup(t)
			it := f.add(t, factory.Item{Title: "done", State: factory.StateLanded, Assignee: "sam"})
			if _, err := f.desk.Pull(worker("idle", "sam")); !errors.Is(err, lease.ErrNoJob) {
				t.Fatal(err)
			}
			path := f.store.ItemPath(it.ID)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			data = bytes.ReplaceAll(data, []byte(`"landed"`), []byte(`"queued"`))
			target := path
			if replace {
				target += ".tmp"
			}
			if err := os.WriteFile(target, data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(target, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			if replace {
				if err := os.Rename(target, path); err != nil {
					t.Fatal(err)
				}
			}
			held, err := f.desk.Pull(worker("idle", "sam"))
			if err != nil || held.Job != it.ID {
				t.Fatalf("preserved-mtime enqueue missed: job %d, %v", held.Job, err)
			}
		})
	}
}

// A warm desk must still see another desk's handback and a broken
// replacement immediately, even if a caller edited its previous answer.
func TestIdleLeaseReadsFollowOtherDesks(t *testing.T) {
	f := setup(t)
	f.add(t, factory.Item{Assignee: "sam"})
	held, err := f.desk.Pull(worker("slot", "sam"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		live, err := f.desk.Live()
		if err != nil || len(live) != 1 || live[0].ID != held.ID {
			t.Fatalf("live leases %v, %v", live, err)
		}
		live[0].ID = "changed locally"
	}
	if err := f.open(t).HandBack(held.ID, held.Worker); err != nil {
		t.Fatal(err)
	}
	if live, err := f.desk.Live(); err != nil || len(live) != 0 {
		t.Fatalf("after handback: %v, %v", live, err)
	}
	if err := os.WriteFile(f.desk.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.desk.Unheld(); err == nil {
		t.Fatal("broken lease file treated as an empty desk")
	}
}

// A second server can replace the document with one of the same size and
// modification time. An old heartbeat must never write the first hold back.
func TestIdleLeaseRenewAfterProcessReplacement(t *testing.T) {
	const rootEnv = "CODEAF_TEST_LEASE_ROOT"
	at := time.Unix(100, 0).UTC()
	if root := os.Getenv(rootEnv); root != "" {
		st, err := store.Open(root)
		if err != nil {
			t.Fatal(err)
		}
		child := &fixture{store: st, now: at}
		other := child.open(t)
		live, err := other.LiveReadOnly()
		if err != nil || len(live) != 1 {
			t.Fatalf("child read: %v, %v", live, err)
		}
		if err := other.HandBack(live[0].ID, "old"); err != nil {
			t.Fatal(err)
		}
		if _, err := other.Pull(worker("new", "sam")); err != nil {
			t.Fatal(err)
		}
		return
	}

	f := setup(t)
	f.now = at
	f.add(t, factory.Item{Assignee: "sam"})
	held, err := f.desk.Pull(worker("old", "sam"))
	if err != nil {
		t.Fatal(err)
	}
	path := f.desk.Path()
	stamp := func() os.FileInfo {
		t.Helper()
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	before := stamp()
	if live, err := f.desk.Live(); err != nil || len(live) != 1 || live[0].ID != held.ID {
		t.Fatalf("initial hold: %v, %v", live, err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), rootEnv+"="+f.store.Root())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("second desk: %v, %s", err, out)
	}
	if after := stamp(); after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("replacement must preserve size and modification time")
	}

	f.now = f.now.Add(lease.RenewalSettles)
	if _, err := f.desk.Renew(held.ID, held.Worker); !errors.Is(err, lease.ErrNoLease) {
		t.Fatalf("old renewal: %v, want no lease", err)
	}
	live, err := f.desk.Live()
	if err != nil || len(live) != 1 || live[0].Worker != "new" {
		t.Fatalf("replacement hold: %v, %v", live, err)
	}
	if _, err := f.desk.Renew(live[0].ID, "new"); err != nil {
		t.Fatal(err)
	}
	saved, err := f.open(t).LiveReadOnly()
	if err != nil || len(saved) != 1 || saved[0].Worker != "new" || !saved[0].HeartbeatAt.Equal(f.now) {
		t.Fatalf("saved renewal: %v, %v", saved, err)
	}
}
