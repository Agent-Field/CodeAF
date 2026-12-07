package store

import "sync/atomic"

var readObserver atomic.Pointer[func(string)]

// Observe lets tests prove how many store reads a request makes. The callback
// must be safe to call concurrently. Stop removes this observation.
func Observe(fn func(op string)) (stop func()) {
	readObserver.Store(&fn)
	return func() { readObserver.CompareAndSwap(&fn, nil) }
}

func note(op string) {
	if fn := readObserver.Load(); fn != nil {
		(*fn)(op)
	}
}
