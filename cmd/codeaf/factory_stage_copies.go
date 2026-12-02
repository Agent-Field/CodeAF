package main

import (
	"reflect"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/session"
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
		if now := stepCopiesOf(c.agent.TaskCopies(c.copiesMark)); now.Total > 0 && !reflect.DeepEqual(now, last) {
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

// stepCopiesOf is the step's copies as its conversation's task copies say
// them: how many ended of how many, and each copy's title, plain word and its
// worker's test receipts ([session.Agent.TaskCopies]).
func stepCopiesOf(rows []session.TaskCopy) factory.StepCopies {
	var out factory.StepCopies
	for _, row := range rows {
		out.Total++
		if row.Ended() {
			out.Done++
		}
		out.Each = append(out.Each, factory.CopyTests{Title: row.Title, State: row.Word, Tests: row.Tests})
	}
	return out
}
