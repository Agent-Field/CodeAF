package main

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// watchCopies relays how far a fanned-out step's copies have got: the tasks
// its conversation handed out this round and how many of them ended. It reads
// the conversation's own task graph once a second and relays only a change,
// so a step that hands out nothing records nothing.
func (c *stageConversation) watchCopies() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var last factory.StepCopies
	for {
		ended, total := c.agent.TaskTally(c.copiesMark)
		if now := (factory.StepCopies{Done: ended, Total: total}); total > 0 && now != last {
			last = now
			c.copies(now)
		}
		select {
		case <-c.closing:
			return
		case <-tick.C:
		}
	}
}
