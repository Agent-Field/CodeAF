package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ── Retry on a run row ──────────────────────────────────────────────────────
//
// A TASK THE CONVERSATION HANDED OVER IS A RUN, and its row is not a node of
// this session's tree (task_app_runs.go), so Retry, which re-arms a node,
// found nothing and answered "no task N in this session" on a row the person
// could see. A run row that failed or was stopped is retried here: its work
// starts again, under the row's title and the instructions its store kept, as
// a fresh run through the same start door every hand-off takes, admission,
// placement and spend limits included.
//
// THE RETRY IS A NEW RUN WITH ITS OWN NUMBER. A run's number is its store's
// root, and the old store is kept beside the plan for good (planArchivePaths),
// so reusing the number would give two stores one root and the page would
// read the old ending over the new attempt. The stopped row stays what it
// was: what happened to that attempt does not change.

// runRowRetryable says a run row's work can be started again by Retry: it
// ended without finishing (failed, or stopped by a person or a limit), it is
// a task's work rather than a job's process, and no program owns it.
func runRowRetryable(row TaskNotice) bool {
	return row.State == TaskFailed && row.RetriedAs == 0 && row.Kind != TaskKindJob && strings.TrimSpace(row.Program) == ""
}

// runRowOffersRetry says the app offers Retry on a run row: its work can be
// started again ([runRowRetryable]) and it kept the instructions to start it
// with. task.changed and the saved read both ask this one question, so they
// never disagree.
func (a *Agent) runRowOffersRetry(row TaskNotice) bool {
	return runRowRetryable(row) && runRowOffersRetryWith(row, a.runRowBrief(row))
}

// runRowOffersRetryWith is [runRowOffersRetry] with the instructions a reader
// has already found for the row (its own, or its store's): the pending
// start's are the last place either reader looks, as [Agent.runRowBrief] does.
func runRowOffersRetryWith(row TaskNotice, brief string) bool {
	return runRowRetryable(row) && (strings.TrimSpace(brief) != "" || row.PendingRun != nil && strings.TrimSpace(row.PendingRun.Brief) != "")
}

// retryRunRow starts a failed or stopped run row's work again as a fresh run
// ([runRowRetryable] says which rows). Its caller is [Agent.RetryTask], which
// holds the journal and has checked this agent may start work.
//
// IT DECIDES ON THE ROW AS IT IS NOW: row may be a copy read before another
// press retried it, so the row is read again under the per-row guard, and
// a row an earlier press already marked retried starts nothing.
func (a *Agent) retryRunRow(row TaskNotice) error {
	if _, busy := a.runRetries.LoadOrStore(row.ID, true); busy {
		return fmt.Errorf("task %d is being retried already", row.ID)
	}
	defer a.runRetries.Delete(row.ID)
	asked := row.ID
	row, ok := a.appRunRow(asked)
	if !ok {
		return fmt.Errorf("no task %d in this session", asked)
	}
	if err := runRowRetryRefusal(row); err != nil {
		return err
	}
	brief := a.runRowBrief(row)
	if brief == "" {
		return fmt.Errorf("task %d kept no instructions to run again", row.ID)
	}
	g := a.graph()
	if chatRunEngine == nil || g == nil || g.planPath() == "" {
		return errRunRoadUnavailable
	}
	title := strings.TrimSpace(row.Title)
	if title == "" {
		title = taskPersonTitle(brief)
	}
	// PLACED BEFORE IT IS NUMBERED: a place refused here reserves no number
	// and sets aside no source for a run that will never start.
	stand, err := a.runRowStand(context.Background(), row, title, brief)
	if err != nil {
		return err
	}
	id := g.reserve()
	a.expectRunSource(id, row.Source)
	if err := a.startKnownTaskRun(context.Background(), id, title, brief, nil, stand, ""); err != nil {
		a.runSources.Delete(id)
		if refusal := (standsElsewhereError{}); errors.As(err, &refusal) {
			return refusal
		}
		return errors.New(runDidNotStart(id, err))
	}
	// THE STOPPED ROW SAYS WHICH RUN TOOK ITS WORK ON, read again so nothing
	// published meanwhile is lost, and it offers Retry no more.
	if kept, ok := a.appRunRow(row.ID); ok {
		kept.RetriedAs = id
		a.publishRunRow(g, kept)
	}
	return nil
}

// runRowRetryRefusal says, in one sentence, why a run row's work cannot be
// started again; nil when it can ([runRowRetryable]).
func runRowRetryRefusal(row TaskNotice) error {
	switch name := strings.TrimSpace(row.Program); {
	case row.State != TaskFailed:
		return fmt.Errorf("task %d has not failed or stopped, so there is nothing to retry", row.ID)
	case name != "":
		return fmt.Errorf("task %d was %s's work; ask %s for it again", row.ID, name, name)
	case row.RetriedAs != 0:
		return fmt.Errorf("task %d was already retried as task %d", row.ID, row.RetriedAs)
	case !runRowRetryable(row):
		return fmt.Errorf("task %d is a process, not a task, and cannot be retried", row.ID)
	}
	return nil
}

// runRowBrief is the instructions a run row's work was given: the row's own,
// else its task's in the store it ran under, else the ones it waited with.
func (a *Agent) runRowBrief(row TaskNotice) string {
	if brief := strings.TrimSpace(row.Brief); brief != "" {
		return brief
	}
	stores, _, closeStores := a.openPlanReadHandles()
	defer closeStores()
	key := appRunRowKey(row)
	for _, store := range stores {
		if task := store.Task(key); task != nil && strings.TrimSpace(task.Description) != "" {
			return strings.TrimSpace(task.Description)
		}
	}
	if row.PendingRun != nil {
		return strings.TrimSpace(row.PendingRun.Brief)
	}
	return ""
}

// runRowStand is where a retried run works: the workspace set the run was
// declared over when it had one, else the ground its copy was cut from, else
// where the conversation's own task door would put it.
//
// A WORKSPACE SET IS KEPT WHOLE AND ADMITTED AGAIN. Every root comes back
// with its slot and its access, so no secondary root is dropped and a
// read-only primary is not reopened writable, and the set passes the same
// admission a new run's does ([admitWorkspaceSetRequest]): a source that
// moved, overlaps another or lost its identity refuses the retry.
func (a *Agent) runRowStand(ctx context.Context, row TaskNotice, title, brief string) (taskStand, error) {
	request := retryWorkspaceSetRequest(row.WorkspaceSet)
	if request == nil && row.PendingRun != nil {
		request = cloneWorkspaceSetRequest(row.PendingRun.WorkspaceSet)
	}
	if request != nil {
		return a.workspaceSetStand(ctx, request)
	}
	if row.Copy != nil && strings.TrimSpace(row.Copy.Ground) != "" {
		return taskStand{dir: row.Copy.Ground, mode: row.Copy.Mode}, nil
	}
	if row.PendingRun != nil && strings.TrimSpace(row.PendingRun.Ground) != "" {
		return taskStand{dir: row.PendingRun.Ground, mode: row.PendingRun.Mode}, nil
	}
	return a.taskGroundOrStandingIn(taskSpec{title: title, request: brief, brief: brief, acceptance: taskPersonAcceptance}), nil
}

// workspaceSetStand admits request as [Agent.StartTaskInWorkspaceSet] admits
// a new one and stands the run in its primary root.
func (a *Agent) workspaceSetStand(ctx context.Context, request *WorkspaceSetRequest) (taskStand, error) {
	if !WorkspaceOwnershipEnabled(a.config.Place) || !bashBeltAsked() {
		return taskStand{}, errors.New("this task worked over several folders, and workspace sets need private task placement and the Bash task engine")
	}
	if err := admitWorkspaceSetRequest(ctx, a.config.Place, request); err != nil {
		return taskStand{}, err
	}
	primary := request.Roots[0]
	for _, root := range request.Roots {
		if root.Slot == request.Primary {
			primary = root
		}
	}
	return taskStand{dir: primary.Source, mode: TaskModeMirror, workspaceSet: request}, nil
}

// retryWorkspaceSetRequest declares a run's saved workspace set again for a
// new run: each root by its admitted source identity, slot and access, and a
// landing only where the saved root had one. nil for no set.
func retryWorkspaceSetRequest(set *WorkspaceSet) *WorkspaceSetRequest {
	if set == nil {
		return nil
	}
	request := &WorkspaceSetRequest{Primary: set.Primary}
	for _, use := range set.Roots {
		root := WorkspaceRootRequest{SourceURI: use.SourceURI, Slot: use.Slot, Access: use.Access, LandingURI: use.Landing}
		if use.Copy != nil {
			root.Source = use.Copy.Ground
			if root.SourceURI == "" {
				root.SourceURI = use.Copy.GroundURI
			}
		}
		request.Roots = append(request.Roots, root)
	}
	return request
}
