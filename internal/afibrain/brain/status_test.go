package brain_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
)

// In a replay, afi.brain.status says what the virtual time is, so a
// screenshot shows which day of the fixture it is; live, it says nothing.
func TestStatusReportsTheReplayTime(t *testing.T) {
	w := newWorld(t)
	live, err := w.b.Status(ctx, personal)
	if err != nil || live.ReplayAt != nil {
		t.Fatalf("live status %+v %v", live, err)
	}
	d := w.deps()
	d.Replay = true
	got, err := brain.New(d).Status(ctx, personal)
	if err != nil || got.ReplayAt == nil || !got.ReplayAt.Equal(*w.now) {
		t.Fatalf("replay status %+v %v, want replayAt %v", got, err, *w.now)
	}
}
