package session

import (
	"cmp"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// TaskSeq is the number of the last task this conversation's graph gave out,
// 0 when it gave none. A reader keeps it as a mark, so [Agent.TaskTally]
// counts only the tasks handed out after it.
func (a *Agent) TaskSeq() uint64 {
	g := a.tasker()
	if g == nil {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.seq
}

// TaskTally is how many tasks the conversation itself handed out after the
// task numbered after (a sub-task a task handed out is not counted), and how
// many of those have ended with an answer: done, failed or unverified. A task
// that was interrupted has not ended; nothing found out about its work.
func (a *Agent) TaskTally(after uint64) (ended, total int) {
	g := a.tasker()
	if g == nil {
		return 0, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, n := range g.nodes {
		if id <= after || n.parent != 0 || g.deleted[id] || (n.owner != nil && n.owner != a) {
			continue
		}
		total++
		switch n.state {
		case TaskDone, TaskFailed, TaskUnverified:
			ended++
		}
	}
	return ended, total
}

// TaskCopy is one task the conversation handed out, as [Agent.TaskCopies]
// reads it: its title, its state and what its last worker's own test runs
// said, per command ([TaskNode.tests]; none when it ran no test that stated
// outcomes).
type TaskCopy struct {
	ID    uint64
	Title string
	State TaskState
	// Word is the copy's plain word, the one its task row says ([ProjectTask]).
	Word  string
	Tests []factory.TestCounts
}

// Ended says the copy ended with an answer: done, failed or unverified, as
// [Agent.TaskTally] counts it.
func (c TaskCopy) Ended() bool {
	switch c.State {
	case TaskDone, TaskFailed, TaskUnverified:
		return true
	}
	return false
}

// TaskCopies is [Agent.TaskTally]'s rows: every task the conversation itself
// handed out after the task numbered after, in the order it handed them out.
// The tally's counts are these rows counted, so the two never disagree.
func (a *Agent) TaskCopies(after uint64) []TaskCopy {
	g := a.tasker()
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []TaskCopy
	for id, n := range g.nodes {
		if id <= after || n.parent != 0 || g.deleted[id] || (n.owner != nil && n.owner != a) {
			continue
		}
		word := ProjectTask(n.noticeLocked(0).StatusFacts()).Word
		out = append(out, TaskCopy{ID: id, Title: n.spec.title, State: n.state, Word: word, Tests: append([]factory.TestCounts(nil), n.tests...)})
	}
	slices.SortFunc(out, func(x, y TaskCopy) int { return cmp.Compare(x.ID, y.ID) })
	return out
}
