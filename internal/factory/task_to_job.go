package factory

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// ErrTaskBusyForJob is a hand-over of a task that runs or is done: stop it,
// or send it back, first.
var ErrTaskBusyForJob = errors.New("this task is running or done: stop it or send it back, then hand it to the Factory")

// CheckHandToJob says whether a may hand task t to a new Factory job: only
// someone who may change who does it ([MayChangeDoer]), never a task that is
// already a Factory job, and never while it runs or once it is done.
// reviewed is whether Afi's work on t waits for the task owner to accept it where it
// is ([ReviewsAgentWork]).
//
// A JOB IS A NEW DOER (review round 8 of PR 3170): whoever looked after the
// project handed the owner's Afi task, its review open, to a Factory job; the
// review was gone, and the task was done when the job ended. Now a hand-over
// is a change of who does it: refused while the review waits, from anyone
// (ErrInReviewDoer), and refused to anyone but the owner on Afi's work that
// would be reviewed (ErrReviewedDoer).
func CheckHandToJob(t WorkstreamTask, a TaskActor, reviewed bool) error {
	if _, job := IsJobTask(t.ID); job || t.DoneBy.Kind == TaskByFactory {
		return TaskInvalid("this task is already a Factory job")
	}
	if !MayChangeDoer(t, a) {
		return TaskRefused("only the task's owner or whoever looks after the workstream changes who does it")
	}
	if t.State == TaskRunning || t.State == TaskDone {
		return ErrTaskBusyForJob
	}
	if InReview(t) {
		return TaskRefused(ErrInReviewDoer)
	}
	if reviewed && t.DoneBy.Kind == TaskByAfi && !a.owns(t) {
		return TaskRefused(ErrReviewedDoer)
	}
	return nil
}

// HandToJob is task t handed to Factory job n. The job's task keeps what a
// person set on t (owner, what it waits on, due date, heading: [JobOverlay]),
// every task of all that waited on t waits on the job instead, and one line
// on the thread says who handed it. Nothing of the job is copied.
func HandToJob(t WorkstreamTask, n int, all []WorkstreamTask, by TaskEventBy, newID func() string, now time.Time) (overlay WorkstreamTask, rewait []WorkstreamTask, line WorkstreamTaskEvent) {
	stamp := now.UTC().Format(time.RFC3339Nano)
	id := JobTaskID(n)
	overlay = JobOverlay(WorkstreamTask{
		ID: id, WS: t.WS, Owner: t.Owner, DoneBy: TaskDoneBy{Kind: TaskByFactory, Job: n}, CameFrom: TaskCameFrom{Kind: TaskByFactory},
		WaitingOn: t.WaitingOn, Due: t.Due, Group: t.Group, Title: t.Title, CreatedBy: t.CreatedBy, CreatedAt: t.CreatedAt, UpdatedAt: stamp,
	})
	for _, o := range all {
		if o.ID == t.ID || !slices.Contains(o.WaitingOn, t.ID) {
			continue
		}
		waits := make([]string, 0, len(o.WaitingOn))
		for _, w := range o.WaitingOn {
			if w == t.ID {
				w = id
			}
			if !slices.Contains(waits, w) {
				waits = append(waits, w)
			}
		}
		o.WaitingOn = waits
		o.Rev, o.UpdatedAt = o.Rev+1, stamp
		rewait = append(rewait, o)
	}
	line = WorkstreamTaskEvent{ID: newID(), Task: id, At: stamp, By: by, Kind: TaskEventHanded, Text: fmt.Sprintf("from %s to the Factory as job #%d", DoerWords(t.DoneBy), n)}
	return overlay, rewait, line
}
