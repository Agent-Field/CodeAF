package main

import (
	"context"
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
func (b *appBackend) mediaTaskProvenance(ctx context.Context, agent, owner string) (func(*appwire.MediaSource), func()) {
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
	var pages func(uint64) session.AppTaskView
	var loaded bool
	return func(out *appwire.MediaSource) {
		if ctx.Err() != nil || transcript == "" || out.StepID == "" {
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
		if !loaded {
			pages = session.ReadTaskMediaPages(ctx, transcript)
			loaded = true
		}
		if pages == nil {
			return
		}
		task, found := tasks[id]
		if !found {
			task = pages(number)
			tasks[id] = task
		}
		title := task.Title
		hasJournalSteps := len(task.Steps) != 0
		if live != nil && appMediaStepIndex(task.Steps, out.StepID) == -1 {
			if active, ok := live.LiveTaskMediaPage(number); ok {
				task = active
				task.StepsKnown = active.StepsKnown && !hasJournalSteps
				if title == "" {
					title = active.Title
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		out.TaskTitle = clipUTF8Bytes(redact.Secrets(strings.TrimSpace(title)), 240)
		if at := appMediaStepIndex(task.Steps, out.StepID); at >= 0 {
			out.StepTitle = clipUTF8Bytes(redact.Secrets(appStepTitle(task.Steps[at])), 240)
			if task.StepsKnown {
				out.StepOrdinal, out.StepCount = at+1, len(task.Steps)
			}
		}
	}, endRead
}

// appMediaStepIndex distinguishes a miss (-1) from conflicting matches (-2).
func appMediaStepIndex(steps []session.AppTaskStep, id string) int {
	found := -1
	for i, step := range steps {
		if id != step.Call && id != step.ID {
			continue
		}
		if found >= 0 {
			return -2
		}
		found = i
	}
	return found
}

func appOwnsPictureStep(live *appLive, transcript, task, step string) bool {
	if task == "" && step == "" {
		return true
	}
	owner, local, ok := appSplitID(task)
	number, err := strconv.ParseUint(local, 10, 64)
	if !ok || err != nil || number == 0 || step == "" || owner != appAgentID(transcript) || task != appTaskID(owner, number) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), appMediaGetTime)
	defer cancel()
	pages := session.ReadTaskMediaPages(ctx, transcript)
	if pages == nil {
		return false
	}
	if at := appMediaStepIndex(pages(number).Steps, step); at != -1 {
		return at >= 0 && ctx.Err() == nil
	}
	if reader := live.conn.mediaTasks; reader != nil && ctx.Err() == nil {
		page, ok := reader.LiveTaskMediaPage(number)
		return ok && appMediaStepIndex(page.Steps, step) >= 0 && ctx.Err() == nil
	}
	return false
}
