package serve

import (
	"container/list"
	"context"
	"runtime"
	"strings"
	"sync"
)

// boardAdmission bounds request CPU before settlement or any handler lock is
// acquired. Explicit waiters prevent a newly arriving request overtaking one
// already queued. Long polls and event streams never hold an admission slot.
type boardAdmission struct {
	mu            sync.Mutex
	limit, active int
	waiting       list.List
	onQueue       func() // Deterministic test synchronization; nil in production.
}

type boardWaiter struct {
	ready   chan struct{}
	granted bool
}

func (g *boardAdmission) enter(ctx context.Context) (func(), error) {
	g.mu.Lock()
	if err := ctx.Err(); err != nil {
		g.mu.Unlock()
		return nil, err
	}
	if g.limit == 0 {
		g.limit = max(1, runtime.NumCPU())
	}
	if g.active < g.limit && g.waiting.Len() == 0 {
		g.active++
		g.mu.Unlock()
		return g.leave, nil
	}
	w := &boardWaiter{ready: make(chan struct{})}
	element := g.waiting.PushBack(w)
	if g.onQueue != nil {
		g.onQueue()
	}
	g.mu.Unlock()
	select {
	case <-w.ready:
		return g.leave, nil
	case <-ctx.Done():
		g.mu.Lock()
		granted := w.granted
		if !granted {
			g.waiting.Remove(element)
		}
		g.mu.Unlock()
		if granted {
			g.leave()
		}
		return nil, ctx.Err()
	}
}

func (g *boardAdmission) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.active--
	if head := g.waiting.Front(); head != nil {
		w := head.Value.(*boardWaiter)
		g.waiting.Remove(head)
		g.active++
		w.granted = true
		close(w.ready)
	}
}

func heavyBoardRequest(path string) bool {
	// These routes answer finite board/job/project requests. Streams elsewhere
	// have their own batching and must not occupy this request-wide CPU budget.
	return path == "/v1/queue" || path == "/v1/jobs" || strings.HasPrefix(path, "/v1/jobs/") || path == "/v1/workstreams" || strings.HasPrefix(path, "/v1/workstreams/")
}
