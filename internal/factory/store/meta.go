package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/filelock"
)

// SourceMeta is what a polling source last said about itself: when a read
// last succeeded, when one was last tried, and the trouble when the last try
// failed. It lives on disk beside the items, at <root>/sources.json, because
// THE PROCESS THAT POLLS IS NOT ALWAYS THE ONE THAT DRAWS: a window and the
// engine behind it may both poll, taking turns through the poller lock, and
// whichever read last, every window draws from this one file.
type SourceMeta struct {
	Polled  time.Time `json:"polled,omitzero"`
	Tried   time.Time `json:"tried,omitzero"`
	Trouble string    `json:"trouble,omitempty"`
	// Polling is true while a read is in flight. The poll writes it at the
	// start and the end of each read, and [Store.ClearBusy] takes it off when
	// a process starts, so a poll a crash cut short never reads as running.
	Polling bool `json:"polling,omitempty"`
	// Reading, Read and Of are the read's progress while Polling: the
	// repository being read now and how many of how many are done. They are
	// zeroed with Polling.
	Reading string `json:"reading,omitempty"`
	Read    int    `json:"read,omitempty"`
	Of      int    `json:"of,omitempty"`
	// Items is how many issues and pull requests the read has listed so far,
	// across every repository, zeroed with the rest.
	Items int `json:"items,omitempty"`
	// Reads are the source's newest completed reads, newest first, at most
	// [SourceReadsKept] ([SourceMeta.Logged]).
	Reads []SourceRead `json:"reads,omitempty"`
	// Week counts this UTC week's reads, from Monday ([SourceMeta.Logged]).
	Week SourceWeekCount `json:"week,omitzero"`
}

// SourceWeekCount is one UTC week's completed reads and the entries they
// listed; a read in a later week starts the count again.
type SourceWeekCount struct {
	Start  time.Time `json:"start,omitzero"`
	Reads  int       `json:"reads,omitempty"`
	Listed int       `json:"listed,omitempty"`
}

// SourceRead is one completed read of a source: when, how many entries it
// listed, how many of those were new jobs, and its trouble words when it
// failed.
type SourceRead struct {
	At      time.Time `json:"at"`
	Count   int       `json:"count"`
	New     int       `json:"new"`
	Trouble string    `json:"trouble,omitempty"`
}

// WeekOf is the source's [factory.SourceWeek] at now from its read count and
// the floor's items; a count from an earlier week reads as none.
func (m SourceMeta) WeekOf(name string, items []factory.Item, now time.Time) *factory.SourceWeek {
	start := factory.WeekStart(now)
	week := factory.SourceWeek{Start: start}
	if m.Week.Start.Equal(start) {
		week.Reads, week.Listed = m.Week.Reads, m.Week.Listed
	}
	week.Jobs, week.Waiting = factory.WeekJobs(items, name, start)
	if week.Reads == 0 && week.Jobs == 0 {
		return nil
	}
	return &week
}

// SourceReadsKept is how many reads a source's log keeps.
const SourceReadsKept = 20

// Logged is m with read first in its log, cut to [SourceReadsKept].
func (m SourceMeta) Logged(read SourceRead) SourceMeta {
	if start := factory.WeekStart(read.At); !m.Week.Start.Equal(start) {
		m.Week = SourceWeekCount{Start: start}
	}
	m.Week.Reads++
	m.Week.Listed += read.Count
	m.Reads = append([]SourceRead{read}, m.Reads...)
	if len(m.Reads) > SourceReadsKept {
		m.Reads = m.Reads[:SourceReadsKept]
	}
	return m
}

type metaDoc struct {
	Schema  int                   `json:"schema"`
	Sources map[string]SourceMeta `json:"sources"`
	// Rail is the day's rail in dollars, the most the floor may spend in a
	// day, and 0 when none is set. It lives in this one record beside the
	// sources because it is the floor's, not an item's, and a second file for
	// one number is a second lock for one number.
	Rail float64 `json:"rail,omitempty"`
	// ReadCost is what the last triage read cost in dollars, and ReadSum and
	// Reads the running total and count, whose quotient is the average a
	// whole-floor refresh is estimated at. They are the same dollars the read
	// put on the spend ledger, kept here so the floor never scans the ledger
	// to draw one figure.
	ReadCost float64 `json:"read_cost,omitempty"`
	ReadSum  float64 `json:"read_sum,omitempty"`
	Reads    int     `json:"reads,omitempty"`
	// Marked is the floor's own marks, by item id, in the order they were
	// made, and Foreman the floor's own conversation by its session file
	// (marks.go). Both are the floor's and not an item's, so they live in
	// this one record for the reason Rail does.
	Marked  []int  `json:"marked,omitempty"`
	Foreman string `json:"foreman,omitempty"`
	// Scouts is every Look closer's cost, newest last, cut to the last
	// [ScoutsKept]: the floor's own ledger for the scout's limits and its
	// price, the same dollars the scout put on the spend ledger.
	Scouts []ScoutNote `json:"scouts,omitempty"`
}

// MetaPath is <root>/sources.json.
func (st *Store) MetaPath() string { return filepath.Join(st.root, "sources.json") }

// SourceMeta reads one source's record; a source that never polled answers
// the zero record and no error.
func (st *Store) SourceMeta(name string) (SourceMeta, error) {
	if st == nil {
		return SourceMeta{}, nil
	}
	d, err := st.readMeta()
	if err != nil {
		return SourceMeta{}, err
	}
	return d.Sources[name], nil
}

// SetSourceMeta writes one source's record, keeping the others, as one
// read-modify-write under the file's flock.
func (st *Store) SetSourceMeta(name string, m SourceMeta) error {
	if st == nil {
		return errors.New("factory store: no store")
	}
	if err := os.MkdirAll(st.root, 0o700); err != nil {
		return err
	}
	return st.underLock(filepath.Join(st.root, "sources.lock"), func() error {
		d, err := st.readMeta()
		if err != nil {
			return err
		}
		if d.Sources == nil {
			d.Sources = map[string]SourceMeta{}
		}
		d.Sources[name] = m
		d.Schema = Schema
		data, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			return err
		}
		return writeAtomic(st.MetaPath(), append(data, '\n'))
	})
}

// Rail reads the day's rail; no rail is 0 and no error.
func (st *Store) Rail() (float64, error) {
	if st == nil {
		return 0, nil
	}
	d, err := st.readMeta()
	return d.Rail, err
}

// SetRail writes the day's rail, keeping every source's record, as one
// read-modify-write under the file's flock. 0 takes the rail off; A RAIL IS
// NEVER BELOW NOTHING.
func (st *Store) SetRail(usd float64) error {
	if st == nil {
		return errors.New("factory store: no store")
	}
	if usd < 0 {
		return errors.New("factory store: a rail is never below nothing")
	}
	if err := os.MkdirAll(st.root, 0o700); err != nil {
		return err
	}
	return st.underLock(filepath.Join(st.root, "sources.lock"), func() error {
		d, err := st.readMeta()
		if err != nil {
			return err
		}
		d.Rail = usd
		d.Schema = Schema
		data, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			return err
		}
		return writeAtomic(st.MetaPath(), append(data, '\n'))
	})
}

func (st *Store) readMeta() (metaDoc, error) {
	data, err := os.ReadFile(st.MetaPath())
	if err != nil {
		if os.IsNotExist(err) {
			return metaDoc{}, nil
		}
		return metaDoc{}, err
	}
	var d metaDoc
	if err := json.Unmarshal(data, &d); err != nil {
		return metaDoc{}, fmt.Errorf("factory store: cannot read sources.json: %w", err)
	}
	if d.Schema > Schema {
		return metaDoc{}, fmt.Errorf("%w: sources.json", ErrNewer)
	}
	return d, nil
}

// TryPoller takes the floor's one poller lock without waiting: true and a
// release when this process may poll now, false when another process on this
// machine already is. TWO WINDOWS MUST NOT BOTH POLL ONE FLOOR: they would
// race to create the same forge item twice, and spend the rate limit twice.
func (st *Store) TryPoller() (release func(), ok bool) { return st.tryLock("poll.lock") }

// TryTriager takes the floor's one triage lock without waiting, as
// [Store.TryPoller] takes the poll's: TWO WINDOWS MUST NOT BOTH READ ONE NEW
// ITEM, because each read is a model call somebody pays for. It is a lock of
// its own rather than the poller's, so the process that triages is free to be
// a different one from the process that polls.
func (st *Store) TryTriager() (release func(), ok bool) { return st.tryLock("triage.lock") }

// TryWorker elects one runner for this home across the app and terminal.
// The owner holds the lock until all worker slots stop; another process may
// then reuse the saved credentials without creating another registration.
func (st *Store) TryWorker() (release func(), ok bool) { return st.tryLock("worker.lock") }

func (st *Store) tryLock(name string) (release func(), ok bool) {
	if st == nil {
		return func() {}, false
	}
	if err := os.MkdirAll(st.root, 0o700); err != nil {
		return func() {}, false
	}
	lock, err := os.OpenFile(filepath.Join(st.root, name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, false
	}
	if err := filelock.Lock(lock, true, true); err != nil {
		lock.Close()
		return func() {}, false
	}
	return func() {
		_ = filelock.Unlock(lock)
		_ = lock.Close()
	}, true
}

// changeMeta is one read-modify-write of the meta record under its flock.
func (st *Store) changeMeta(change func(*metaDoc)) error {
	if st == nil {
		return errors.New("factory store: no store")
	}
	if err := os.MkdirAll(st.root, 0o700); err != nil {
		return err
	}
	return st.underLock(filepath.Join(st.root, "sources.lock"), func() error {
		d, err := st.readMeta()
		if err != nil {
			return err
		}
		change(&d)
		d.Schema = Schema
		data, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			return err
		}
		return writeAtomic(st.MetaPath(), append(data, '\n'))
	})
}

// SetPolling marks one source's read as in flight, or no longer, keeping the
// rest of its record.
func (st *Store) SetPolling(name string, on bool) error {
	return st.changeMeta(func(d *metaDoc) {
		if d.Sources == nil {
			d.Sources = map[string]SourceMeta{}
		}
		m := d.Sources[name]
		m.Polling = on
		if !on {
			m.Reading, m.Read, m.Of, m.Items = "", 0, 0, 0
		}
		d.Sources[name] = m
	})
}

// SetReading writes where one source's read is: the repository it is on now
// and how many of how many it has finished, keeping the rest of its record.
// The floor reads it while Polling to say where the read is.
func (st *Store) SetReading(name, repo string, done, of int) error {
	return st.SetReadingItems(name, repo, done, of, 0)
}

// SetReadingItems is [Store.SetReading] with how many items the read has
// listed so far, so the floor can say `200 items so far` while one big
// repository is read.
func (st *Store) SetReadingItems(name, repo string, done, of, items int) error {
	return st.changeMeta(func(d *metaDoc) {
		if d.Sources == nil {
			d.Sources = map[string]SourceMeta{}
		}
		m := d.Sources[name]
		m.Reading, m.Read, m.Of, m.Items = repo, done, of, items
		d.Sources[name] = m
	})
}

// NudgePath is <root>/poll-now, the mark a window touches to ask the poll on
// this machine to read now rather than on its next tick.
func (st *Store) NudgePath() string { return filepath.Join(st.root, "poll-now") }

// NudgePoll asks whichever process polls this floor to read now. IT IS A FILE
// AND NOT A MESSAGE because the window that saves the picker is not always the
// only process that polls: an engine may poll the same floor, and it watches
// this mark's time while it waits.
func (st *Store) NudgePoll() error {
	if st == nil {
		return errors.New("factory store: no store")
	}
	if err := os.MkdirAll(st.root, 0o700); err != nil {
		return err
	}
	now := time.Now()
	if err := os.WriteFile(st.NudgePath(), []byte(now.UTC().Format(time.RFC3339Nano)+"\n"), 0o600); err != nil {
		return err
	}
	return os.Chtimes(st.NudgePath(), now, now)
}

// PollNudged is when the poll was last asked to read now, and the zero time
// when it never was.
func (st *Store) PollNudged() time.Time {
	if st == nil {
		return time.Time{}
	}
	fi, err := os.Stat(st.NudgePath())
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// NoteReadCost remembers one triage read's cost: the last, and the running
// total and count. A read nobody priced (0 or less) is not counted, so the
// average is of real figures only.
func (st *Store) NoteReadCost(usd float64) error {
	if usd <= 0 {
		return nil
	}
	return st.changeMeta(func(d *metaDoc) {
		d.ReadCost = usd
		d.ReadSum += usd
		d.Reads++
	})
}

// ReadCost is the last triage read's cost and the average of every one
// noted; both are 0 when none was.
func (st *Store) ReadCost() (last, avg float64, err error) {
	if st == nil {
		return 0, 0, nil
	}
	d, err := st.readMeta()
	if err != nil || d.Reads == 0 {
		return d.ReadCost, 0, err
	}
	return d.ReadCost, d.ReadSum / float64(d.Reads), nil
}

// TryIntake serializes policy decisions made by the poll and triage workers.
func (st *Store) TryIntake() (release func(), ok bool) { return st.tryLock("intake.lock") }
