package store

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

type boardCache struct {
	mu                               sync.Mutex
	files                            map[string]*sharedFile
	around                           string
	keep                             outputKeep
	next                             time.Time
	at                               time.Time
	value                            *factory.Board
	builds                           atomic.Int64
	retentionFile                    floorFile
	retentionKnown, retentionPresent bool
	diskKeep                         outputKeep
	retentionReads                   atomic.Int64
}

// BoardBuilds counts complete board projections, independently of stat walks.
func (st *Store) BoardBuilds() int64 { return st.board.builds.Load() }

// SharedBoard retains one immutable, sorted board per file version. Files are
// validated afresh on every call, including changes made by another process.
// Retention deadlines and unresolved author lookups also invalidate a reading.
// Unlike List and ListShared, even the returned slice belongs to the store.
func (st *Store) SharedBoard() (*factory.Board, error) {
	st.RecoverQueuedWorkstreamJobs()
	c := &st.board
	c.mu.Lock()
	walk, err := st.sharedFloor()
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	keep, now := st.boardKeep(walk), st.now()
	same := c.value != nil && c.around == walk.around && c.keep == keep && !now.Before(c.at) && (c.next.IsZero() || now.Before(c.next)) && len(c.files) == len(walk.files)
	if same {
		for name, f := range walk.files {
			if c.files[name] != f {
				same = false
				break
			}
		}
	}
	if same {
		b := c.value
		c.mu.Unlock()
		return b, nil
	}
	projected := false
	for _, f := range walk.files {
		projected = projected || f.item.Tier == "" && f.item.Author != "" && factory.RepoOf(f.item) != ""
	}
	// Author resolution may call external code or write a job. Keep it outside
	// the board lock, and leave these transient readings out of the cache.
	if projected {
		c.mu.Unlock()
	}
	items := make([]factory.Item, 0, len(walk.files))
	for _, f := range walk.files {
		it := f.item
		if needsTier(it) {
			it, err = st.readHydrated(it)
			if err != nil {
				return nil, err
			}
		} else {
			st.tierDetail(&it)
		}
		keep.apply(&it, now)
		items = append(items, it)
	}
	b, next := st.buildBoard(items, keep, now)
	if projected {
		return b, nil
	}
	c.at = now
	c.files, c.around, c.keep, c.next, c.value = walk.files, walk.around, keep, next, b
	c.mu.Unlock()
	return b, nil
}

func (st *Store) buildBoard(items []factory.Item, keep outputKeep, now time.Time) (*factory.Board, time.Time) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Created.Equal(items[j].Created) {
			return items[i].ID > items[j].ID
		}
		return items[i].Created.After(items[j].Created)
	})
	b := &factory.Board{Version: uint64(st.board.builds.Add(1)), Items: items, ByID: make(map[int]factory.Item, len(items)), ByPolicyGroup: map[string][]factory.Item{}}
	var next time.Time
	for _, it := range items {
		b.ByID[it.ID] = it
		if factory.IsIssueJob(it) {
			b.Issues = append(b.Issues, it)
		}
		b.ByPolicyGroup[it.PolicyGroup] = append(b.ByPolicyGroup[it.PolicyGroup], it)
		if keep.days > 0 && keep.bytes > 0 && it.Stream != nil {
			for _, line := range it.Stream.Log {
				if line.At.IsZero() {
					continue
				}
				at := line.At.Add(time.Duration(keep.days) * 24 * time.Hour).Add(time.Nanosecond)
				if at.After(now) && (next.IsZero() || at.Before(next)) {
					next = at
				}
			}
		}
	}
	return b, next
}

// FloorSignature validates JSON settlement inputs except runner presence and
// claims. Settlement checks live holds separately, ignoring pure renewals.
// It shares the job walk and decoding with SharedBoard.
func (st *Store) FloorSignature() string {
	walk, err := st.sharedFloor()
	if err != nil {
		return ""
	}
	return walk.signature
}

// The embedded runner policy is validated by the same stat walk as the jobs.
// A local app callback remains live on every reading, because it has no file revision.
func (st *Store) boardKeep(walk *sharedWalk) outputKeep {
	if st.outputPolicy != nil {
		return st.outputKeep()
	}
	c := &st.board
	stamp, present := walk.inputs["runner-settings.json"]
	if !c.retentionKnown || c.retentionPresent != present || c.retentionFile != stamp {
		c.diskKeep = st.outputKeep()
		c.retentionReads.Add(1)
		c.retentionFile, c.retentionPresent, c.retentionKnown = stamp, present, true
	}
	return c.diskKeep
}
