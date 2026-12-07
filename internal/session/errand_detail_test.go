package session

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Agent-Field/codeaf/internal/stated"
)

// An errand's failure detail is only words written for a person: an upstream
// error's own text is never kept beside its reason code.
func TestAnErrandDetailIsOnlyAStatedReason(t *testing.T) {
	if got := ErrandDetail(errors.New(`provider 502: {"error":"upstream /srv/keys"}`)); got != "" {
		t.Fatalf("an upstream error became detail %q", got)
	}
	if got := ErrandDetail(fmt.Errorf("route: %w", stated.New("today's crew spend has reached the daily cap"))); got != "today's crew spend has reached the daily cap" {
		t.Fatalf("a stated reason reads %q", got)
	}
}
