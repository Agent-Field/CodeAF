package stated_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Agent-Field/codeaf/internal/stated"
)

// ONLY WORDS WRITTEN FOR A PERSON ARE SAID TO ONE. An error from upstream (a
// provider's body, a path, a stack) is not; a stated reason is, wherever it
// sits in the chain, and it still answers errors.Is for its cause.
func TestOnlyAStatedReasonIsSaid(t *testing.T) {
	cause := errors.New("cap")
	said := stated.Wrap("today's crew spend has reached the daily cap", cause)
	if words, ok := stated.Words(fmt.Errorf("open manager: %w", said)); !ok || words != "today's crew spend has reached the daily cap" {
		t.Fatalf("a wrapped stated reason reads %q, %v", words, ok)
	}
	if !errors.Is(said, cause) {
		t.Fatal("a stated reason lost its cause")
	}
	if words, ok := stated.Words(errors.New(`provider 502: {"error":"upstream at /srv/x"}`)); ok || words != "" {
		t.Fatalf("an upstream error was said: %q", words)
	}
	if _, ok := stated.Words(nil); ok {
		t.Fatal("nil was said")
	}
}
