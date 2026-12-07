package session

import (
	"context"
	"sync"
)

// JournalHandoff reserves a transcript for a stage between releasing its old
// local view and opening the resumed conversation. The file lock still governs
// processes outside this one.
type JournalHandoff struct {
	key string
}

type journalAdmission struct {
	handoff *JournalHandoff
	opening chan struct{}
}

var journalAdmissions = struct {
	sync.Mutex
	byPath map[string]*journalAdmission
}{byPath: map[string]*journalAdmission{}}

func journalAdmissionFor(key string) *journalAdmission {
	admission := journalAdmissions.byPath[key]
	if admission == nil {
		admission = &journalAdmission{}
		journalAdmissions.byPath[key] = admission
	}
	return admission
}

// ReserveJournal waits for an assembly already opening the transcript to finish
// registering its agent, so the stage can release that agent's lease.
func ReserveJournal(ctx context.Context, path string) (*JournalHandoff, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := journalKey(path)
	claim, opening, err := reserveJournal(key)
	if err != nil {
		return nil, err
	}
	if opening != nil {
		select {
		case <-opening:
		case <-ctx.Done():
			claim.Release()
			return nil, ctx.Err()
		}
	}
	return claim, nil
}

func reserveJournal(key string) (*JournalHandoff, <-chan struct{}, error) {
	journalAdmissions.Lock()
	defer journalAdmissions.Unlock()
	admission := journalAdmissionFor(key)
	if admission.handoff != nil {
		return nil, nil, &SessionLockedError{Path: key}
	}
	claim := &JournalHandoff{key: key}
	admission.handoff = claim
	return claim, admission.opening, nil
}

func (claim *JournalHandoff) Release() {
	journalAdmissions.Lock()
	defer journalAdmissions.Unlock()
	if admission := journalAdmissions.byPath[claim.key]; admission != nil && admission.handoff == claim {
		admission.handoff = nil
		if admission.opening == nil {
			delete(journalAdmissions.byPath, claim.key)
		}
	}
}

func beginJournalAssembly(path string, claim *JournalHandoff) (func(), error) {
	key := journalKey(path)
	journalAdmissions.Lock()
	defer journalAdmissions.Unlock()
	admission := journalAdmissionFor(key)
	if admission.handoff != claim || admission.opening != nil {
		return nil, &SessionLockedError{Path: path}
	}
	admission.opening = make(chan struct{})
	return func() {
		journalAdmissions.Lock()
		defer journalAdmissions.Unlock()
		close(admission.opening)
		admission.opening = nil
		if admission.handoff == nil {
			delete(journalAdmissions.byPath, key)
		}
	}, nil
}

// beginJournalWork admits surface work whose synchronous setup or execution
// cannot hold Agent.mu. A handoff can claim the old view only after that work
// finishes. Turns and compaction use their own running and manual-pass state.
func (a *Agent) beginJournalWork() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.journalClosing {
		return false
	}
	a.journalWork++
	return true
}

func (a *Agent) endJournalWork() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.journalWork--
}
