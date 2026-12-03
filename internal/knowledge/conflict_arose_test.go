package knowledge

import (
	"testing"
	"time"
)

// A disagreement began when its later account was first said; an account
// with no dated evidence leaves it unknown.
func TestConflictAroseAtIsTheLaterAccount(t *testing.T) {
	a, b := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	if got := conflictAroseAt([]string{"c1", "c2"}, map[string]time.Time{"c1": a, "c2": b}); got != b.Format(time.RFC3339Nano) {
		t.Fatalf("arose_at = %q", got)
	}
	if got := conflictAroseAt([]string{"c1", "c3"}, map[string]time.Time{"c1": a}); got != "" {
		t.Fatalf("an undated account gave %q", got)
	}
}
