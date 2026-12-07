package session

import (
	"path/filepath"
	"testing"
)

// A NODE'S TIMELINE KEEPS EVERY MOVE IN ORDER, a repair round with its
// number and finding, and reads back after the node is gone.
func TestATaskTimelineKeepsEveryMoveInOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks", "7"+taskTimelineSuffix)
	appendTaskTimeline(path, TaskTimelineEvent{Phase: TaskPhaseWorking})
	appendTaskTimeline(path, TaskTimelineEvent{Phase: TaskPhaseChecking})
	appendTaskTimeline(path, TaskTimelineEvent{Phase: TaskPhaseRepairing, Round: 1, Rounds: 2, Text: "not done — the restore is empty"})
	appendTaskTimeline(path, TaskTimelineEvent{Phase: TaskPhaseWorking})
	got := ReadTaskTimeline(path)
	if len(got) != 4 || got[0].Phase != TaskPhaseWorking || got[2].Round != 1 || got[2].Rounds != 2 || got[2].Text == "" || got[3].At.Before(got[0].At) {
		t.Fatalf("timeline = %+v", got)
	}
	if ReadTaskTimeline(filepath.Join(t.TempDir(), "none")) != nil {
		t.Fatal("a node with no timeline read one")
	}
}
