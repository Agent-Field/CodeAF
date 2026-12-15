package lease_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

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

// A warm desk must still see another process's handback and a broken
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
