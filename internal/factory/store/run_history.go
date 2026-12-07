package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// RunHistoryFile keeps whether the factory has ever run a job, beside the
// jobs, so clearing or forgetting jobs never forgets it.
const RunHistoryFile = "run-history.json"

// RunHistory is the factory's lifetime run fact. Since is when the history
// began; Complete says it began before the factory's first job, so a missing
// first run is "never run" for certain. FirstRunAt and FirstRunJob are the
// earliest run start it knows: recorded when it happened, or, for a factory
// that had jobs before its history began, the earliest its jobs still showed
// then.
type RunHistory struct {
	Since       time.Time  `json:"since"`
	Complete    bool       `json:"complete,omitempty"`
	FirstRunAt  *time.Time `json:"first_run_at,omitempty"`
	FirstRunJob int        `json:"first_run_job,omitempty"`
}

// NeverRun says the factory has certainly never started a job.
func (h RunHistory) NeverRun() bool { return h.Complete && h.FirstRunAt == nil }

func (st *Store) runHistoryPath() string { return filepath.Join(st.root, RunHistoryFile) }
func (st *Store) runHistoryLock() string { return filepath.Join(st.root, "run-history.lock") }

// RunHistory reads the factory's run history, beginning it on the first read
// when it was never kept.
func (st *Store) RunHistory() (RunHistory, error) {
	if h, ok, err := st.readRunHistory(); ok || err != nil {
		return h, err
	}
	var out RunHistory
	err := st.underLock(st.runHistoryLock(), func() error {
		h, err := st.keptRunHistory()
		out = h
		return err
	})
	return out, err
}

func (st *Store) readRunHistory() (RunHistory, bool, error) {
	var h RunHistory
	raw, err := os.ReadFile(st.runHistoryPath())
	if errors.Is(err, os.ErrNotExist) {
		return h, false, nil
	}
	if err != nil {
		return h, false, err
	}
	if json.Unmarshal(raw, &h) != nil {
		return h, false, errors.New("the factory's run history cannot be read")
	}
	return h, true, nil
}

// keptRunHistory is the history on disk, begun and written when there is
// none. The caller holds the run-history lock.
func (st *Store) keptRunHistory() (RunHistory, error) {
	if h, ok, err := st.readRunHistory(); ok || err != nil {
		return h, err
	}
	h := RunHistory{Since: st.now()}
	highest, err := st.highestID()
	if err != nil {
		return h, err
	}
	h.Complete = highest == 0
	if !h.Complete {
		items, err := st.ListReadOnly()
		if err != nil {
			return h, err
		}
		for _, it := range items {
			if at, ok := runStart(it); ok && (h.FirstRunAt == nil || at.Before(*h.FirstRunAt)) {
				h.FirstRunAt, h.FirstRunJob = &at, it.ID
			}
		}
	}
	return h, st.writeRunHistory(h)
}

func (st *Store) writeRunHistory(h RunHistory) error {
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return writeAtomic(st.runHistoryPath(), append(raw, '\n'))
}

// beginRunHistory begins the history of a factory about to mint its first
// job, so it is complete. The caller holds the mint lock.
func (st *Store) beginRunHistory() error {
	return st.underLock(st.runHistoryLock(), func() error {
		_, err := st.keptRunHistory()
		return err
	})
}

// noteFirstRun records the first run when a write starts an issue job's run
// and the history knows none earlier.
func (st *Store) noteFirstRun(before, after factory.Item) {
	at, ok := runStart(after)
	if !ok {
		return
	}
	if _, was := runStart(before); was {
		return
	}
	_ = st.underLock(st.runHistoryLock(), func() error {
		h, err := st.keptRunHistory()
		if err != nil || (h.FirstRunAt != nil && !at.Before(*h.FirstRunAt)) {
			return err
		}
		h.FirstRunAt, h.FirstRunJob = &at, after.ID
		return st.writeRunHistory(h)
	})
}

// runStart is when an issue job's run started, when it has.
func runStart(it factory.Item) (time.Time, bool) {
	if !factory.IsIssueJob(it) || it.Stream == nil || it.Stream.Started.IsZero() {
		return time.Time{}, false
	}
	return it.Stream.Started, true
}
