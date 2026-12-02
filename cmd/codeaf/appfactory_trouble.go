package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// ── A FACTORY THAT DOES NOT ANSWER: SINCE WHEN, AND HOW MANY TRIES ─────────
//
// Every request this engine sends a factory goes through [appFactoryHub.send],
// so that is where a factory that does not answer is noticed: the first
// failed attempt since it last answered, how many have failed since, and the
// last one's time and words. ANY ANSWER ENDS IT, a refusal included, because
// a factory that answers is reachable whatever it said.
//
// The record is the engine's own, about its own requests to an address the
// person attached, and lives in memory only: a relaunch starts clean. The
// engine retries nothing by itself; the client's next read is the next
// attempt, so no schedule is claimed.

// appFactoryTroubles is the record, per factory origin.
type appFactoryTroubles struct {
	mu sync.Mutex
	by map[string]appwire.FactoryConnectionTrouble
}

// failed notes one attempt to origin that got no answer. A request its caller
// gave up on (the window closed, the call was cancelled) says nothing about
// the factory and is not counted.
func (t *appFactoryTroubles) failed(ctx context.Context, origin, words string, at time.Time) {
	if errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.by == nil {
		t.by = map[string]appwire.FactoryConnectionTrouble{}
	}
	tr, ok := t.by[origin]
	if !ok {
		tr.Since = at
	}
	tr.Attempts++
	tr.LastAt, tr.LastError = at, words
	t.by[origin] = tr
}

// answered ends origin's trouble.
func (t *appFactoryTroubles) answered(origin string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.by, origin)
}

// of is origin's trouble now, nil when it answered last.
func (t *appFactoryTroubles) of(origin string) *appwire.FactoryConnectionTrouble {
	t.mu.Lock()
	defer t.mu.Unlock()
	tr, ok := t.by[origin]
	if !ok {
		return nil
	}
	return &tr
}

// FactoryConnectionTroubleKept marks this backend as one whose factory.list
// says a connection's trouble, which lets hello announce
// factory.connection_trouble.
func (b *appBackend) FactoryConnectionTroubleKept() {}
