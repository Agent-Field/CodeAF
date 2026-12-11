package store

import (
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// noteBacklogReturn keeps a reason in the same write that returns started work.
// A separate worker report can be lost before its completion reaches the factory.
func noteBacklogReturn(before factory.Item, after *factory.Item, now time.Time) {
	// Bring back deliberately clears a dropped run, including its log.
	if factory.JobDoneHow(before) == "dropped" {
		return
	}
	if after.State != factory.StateNew || factory.JobState(*after) == "done" || before.State == factory.StateNew && factory.JobState(before) == factory.JobState(*after) {
		return
	}
	if before.State != factory.StateRunning && before.State != factory.StateQueued && !factory.EverRan(before) {
		return
	}
	// A reason the worker or the loop already logged as the last word stands:
	// the same rule as a worker's own return (run.FinishReport), so a failure
	// left from an earlier step does not pass for the reason of this one.
	if after.Stream != nil {
		if n := len(after.Stream.Log); n > 0 && factory.LineExplainsReturn(*after, after.Stream.Log[n-1]) {
			return
		}
	}
	prior := 0
	if before.Stream != nil {
		prior = len(before.Stream.Log)
	}
	if after.Stream != nil {
		for _, line := range after.Stream.Log[min(prior, len(after.Stream.Log)):] {
			if strings.TrimSpace(line.Text) != "" {
				return
			}
		}
	}
	words := "The job returned to Backlog before it finished. Start it to try again."
	switch {
	case after.Failure != nil && strings.TrimSpace(after.Failure.Detail) != "":
		words = after.Failure.Detail
	case before.Question != "":
		words = "The job returned to Backlog: " + before.Question
	case before.Person() != "" && after.Person() == "":
		words = "The job returned to Backlog because its person was removed."
	}
	if after.Stream == nil {
		after.Stream = &factory.Stream{}
	}
	after.Stream.Log = append(after.Stream.Log, factory.LogLine{At: now, Tone: "said", Text: strings.Join(strings.Fields(words), " ")})
}
