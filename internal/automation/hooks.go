package automation

// hooks.go lets a host hear a run end without polling the store.
//
// It hears only the clock this process holds. One clock runs at a time
// across every window ([Clock]), so a host that must hear every run, whichever
// process ran it, still reads [Store.Changes]; this is the cheap path for the
// process that does hold it. A listener is told after the run's end is
// recorded (read back from the store: over, with its end), never before,
// and must not block: it runs on the clock's own
// goroutine. A panic in one is recovered and dropped.

import "sync"

var hooks struct {
	mu   sync.Mutex
	next int
	fns  map[int]func(Run)
}

// OnRunDone subscribes fn to every run a clock in this process records as
// ended. The answer unsubscribes it.
func OnRunDone(fn func(Run)) (stop func()) {
	hooks.mu.Lock()
	defer hooks.mu.Unlock()
	if hooks.fns == nil {
		hooks.fns = map[int]func(Run){}
	}
	hooks.next++
	id := hooks.next
	hooks.fns[id] = fn
	return func() {
		hooks.mu.Lock()
		defer hooks.mu.Unlock()
		delete(hooks.fns, id)
	}
}

// runDone tells every listener that run ended.
func runDone(run Run) {
	hooks.mu.Lock()
	fns := make([]func(Run), 0, len(hooks.fns))
	for _, fn := range hooks.fns {
		fns = append(fns, fn)
	}
	hooks.mu.Unlock()
	for _, fn := range fns {
		func() {
			defer func() { _ = recover() }()
			fn(run)
		}()
	}
}
