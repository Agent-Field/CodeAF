package main

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/redact"
	"github.com/Agent-Field/codeaf/internal/session"
)

type liveTaskMediaReader interface {
	LiveTaskMediaPage(uint64) (session.AppTaskView, bool)
}

// mediaTaskProvenance borrows only an already-held owner. A media read must
// never reopen a conversation, follow an artifact into another chat, or start
// a task. Repeated media from one task share its page for this reply.
func (b *appBackend) mediaTaskProvenance(agent, owner string) (func(*appwire.MediaSource), func()) {
	var live liveTaskMediaReader
	var transcript string
	endRead := func() {}
	b.locked(func() {
		a := b.agents[agent]
		if a == nil || a.hosted != nil || a.liveRemote != nil || filepath.Base(session.DirOf(a.transcript)) != owner {
			return
		}
		transcript = a.transcript
		if a.live != nil && !a.releasing {
			live = a.live.conn.mediaTasks
			if live == nil {
				live, _ = a.live.conn.Conv.(liveTaskMediaReader)
			}
			if live != nil {
				endRead = b.pinReaderLocked(a)
			}
		}
	})
	tasks := map[string]session.AppTaskView{}
	return func(out *appwire.MediaSource) {
		if transcript == "" || out.StepID == "" {
			return
		}
		chat, id, ok := appSplitID(out.TaskID)
		if !ok || chat != owner {
			return
		}
		number, err := strconv.ParseUint(id, 10, 64)
		if err != nil || number == 0 {
			return
		}
		task, found := tasks[id]
		if !found {
			task = session.ReadTaskMediaPage(transcript, number)
			tasks[id] = task
		}
		if live != nil {
			if active, ok := live.LiveTaskMediaPage(number); ok {
				for _, step := range active.Steps {
					if step.Call == out.StepID {
						task = active
						break
					}
				}
				if task.Title == "" {
					task.Title = active.Title
				}
			}
		}
		out.TaskTitle = clipUTF8Bytes(redact.Secrets(strings.TrimSpace(task.Title)), 240)
		ordinal := 0
		for i, step := range task.Steps {
			if step.Call != out.StepID {
				continue
			}
			if ordinal != 0 {
				return
			}
			ordinal = i + 1
		}
		if ordinal != 0 {
			out.StepTitle = clipUTF8Bytes(redact.Secrets(appStepTitle(task.Steps[ordinal-1])), 240)
			if task.StepsKnown {
				out.StepOrdinal, out.StepCount = ordinal, len(task.Steps)
			}
		}
	}, endRead
}
