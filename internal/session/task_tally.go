package session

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
