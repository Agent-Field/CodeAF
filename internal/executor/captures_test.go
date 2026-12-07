package executor

import (
	"context"
	"testing"
)

// capturingSeat is a seat whose Drain waits for a transcript capture of its own.
type capturingSeat struct{ Seat }

func (capturingSeat) Drain(context.Context) error { return nil }

type nopObserver struct{}

func (nopObserver) Observe(ExecRequest, ExecResult) {}

// A wrapper forwards Drain whether or not anything beneath it captures, so
// "does this seat wait for a capture" is asked of the seat under every
// wrapper, never of the wrapper's method set.
func TestCapturesLooksThroughEveryForwardingWrapper(t *testing.T) {
	wrap := map[string]func(Seat) Seat{
		"environment": func(s Seat) Seat { return WithEnvironment(s, []string{"A=1"}) },
		"gated":       func(s Seat) Seat { return Gated(s, func() error { return nil }) },
		"watched":     func(s Seat) Seat { return Watching(s, nopObserver{}) },
		"fenced":      func(s Seat) Seat { return WithFence(s, &Fence{}) },
	}
	if Captures(Host) || !Captures(capturingSeat{Host}) {
		t.Fatalf("bare seats: host %v, capturing %v", Captures(Host), Captures(capturingSeat{Host}))
	}
	for name, w := range wrap {
		if Captures(w(Host)) {
			t.Errorf("%s over a seat that saves nothing claims to capture", name)
		}
		if !Captures(w(capturingSeat{Host})) {
			t.Errorf("%s hides the capture beneath it", name)
		}
		if !Captures(wrap["environment"](w(capturingSeat{Host}))) {
			t.Errorf("environment over %s hides the capture beneath both", name)
		}
	}
}
