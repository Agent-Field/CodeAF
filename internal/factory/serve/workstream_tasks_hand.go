package serve

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// WHEN THE PEOPLE OR THE FILES CHANGE UNDER A TASK (Workstreams v5, W2 on W4
// and W5): a person who leaves a workstream hands their open tasks to the
// rules' fallback, else the steward; a change to a file's contents stops the
// running tasks that read it on a question to their owner.

func init() { WorkstreamPeopleRemoved, WorkstreamEditLost = handTasksOn, handReviewsOn }

// handTasksOn hands removed people's open tasks, in ws and every workstream
// inside it, to `to`. A Factory task's hand-off is kept as its overlay, as a
// hand-off by hand is. A failure here leaves the people saved and the tasks
// where they were: the save has already happened, and a person can still hand
// each one on by hand.
//
// LEAVING THE PEOPLE LIST IS NOT LOSING THE WORK. removed is who left the
// owner and the shares; a person who can still edit a workstream after the
// save, through a grant to them, to a team they are in, to the whole
// organization or on the workstream it sits in, keeps their tasks in it. The
// Share sheet turns a share into a grant (an end date, an organization's own
// role) by adding the grant first and then taking the share away, and that
// is not anyone leaving. Each workstream is asked on its own, as it now
// stands.
//
// `to` is the remover when they are still in the workstream, else its
// fallback. Only a remover is carried into every workstream inside it; each
// of those falls back to its own fallback, steward or owner, whoever can edit
// it ([Handler.recipientIn]).
func handTasksOn(h *Handler, r *http.Request, wsIDs []string, removed []string, to string) {
	preferred, by := handOnBy(h, r, to)
	if err := h.handTasksAway(h.access(), wsIDs, removed, preferred, by, nil); err != nil {
		slog.Error("could not hand on the open tasks of people who left", "error", err)
	}
}

// handReviewsOn hands on the tasks in review owned by lowered, who stayed
// among ws's people and can no longer edit it, as handTasksOn hands a
// leaver's: their review could not be answered, and it ends as Take it over
// by whoever takes the task ([factory.HandOn]). Their other tasks stay theirs.
func handReviewsOn(h *Handler, r *http.Request, wsIDs []string, lowered []string, to string) {
	preferred, by := handOnBy(h, r, to)
	if err := h.handTasksAway(h.access(), wsIDs, lowered, preferred, by, factory.InReview); err != nil {
		slog.Error("could not end the reviews of people who can no longer edit", "error", err)
	}
}

// lostReviewBy says a review was ended by the server, raised for an owner who
// could no longer edit its project.
var lostReviewBy = factory.TaskEventBy{Kind: factory.TaskBySystem, ID: "organization", Name: "Access change"}

// endReviewNobodyCanAnswer ends the review just raised on t, in the door's
// workstream, whose owner can no longer edit it, as handReviewsOn ends one
// open when they lost edit: the task goes to the workstream's recipient, who
// takes it over ([factory.HandOn]). t as it now stands is returned.
func (h *Handler) endReviewNobodyCanAnswer(ctx context.Context, d *agentDoor, t factory.WorkstreamTask) (factory.WorkstreamTask, error) {
	only := func(x factory.WorkstreamTask) bool { return x.ID == t.ID && factory.InReview(x) }
	if err := h.handTasksAway(h.access(), []string{d.id}, []string{t.Owner.ID}, "", lostReviewBy, only); err != nil {
		return t, err
	}
	return d.task(ctx, t.ID)
}

// handOnBy is who a hand-on prefers (the remover, when they take the work)
// and who it is said by.
func handOnBy(h *Handler, r *http.Request, to string) (string, factory.TaskEventBy) {
	actor := factory.NormalizeHandle(h.orgActor(r))
	by := factory.TaskEventBy{Kind: factory.TaskByPerson, ID: h.orgActor(r), Name: h.personNames()(h.orgActor(r))}
	preferred := ""
	if actor != "" && factory.NormalizeHandle(to) == actor {
		preferred = actor
	}
	return preferred, by
}

// handTasksAway is the one reconciliation every loss of a workstream goes
// through: each of removed who can no longer edit a workstream in wsIDs, as
// acc decides, hands their open tasks in it to that workstream's own
// recipient ([Handler.recipientIn]: preferred, else its fallback, steward or
// owner, the first who can still edit it), the hand-off said by by. Someone
// who still edits it any other way keeps their work. When nobody can take
// it, a task they owned goes to Everyone ([factory.HandOn]). It is safe to
// run again: a task already handed on belongs to someone who can edit it, so
// a second run changes nothing and writes no second hand-off or notice.
// Every workstream is tried; the error joins the ones that failed. only,
// when not nil, is which of their tasks go; the rest stay as they are.
func (h *Handler) handTasksAway(acc *Access, wsIDs []string, removed []string, preferred string, by factory.TaskEventBy, only func(factory.WorkstreamTask) bool) error {
	if h.config.Store == nil || len(removed) == 0 {
		return nil
	}
	names := h.personNames()
	now := acc.time()
	author := ""
	if by.Kind == factory.TaskByPerson {
		author = by.ID
	}
	var failed []error
	for _, id := range wsIDs {
		ws, ok, err := h.config.Store.Workstream(id)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if !ok {
			continue
		}
		gone := map[string]bool{}
		for _, p := range removed {
			if handle := factory.NormalizeHandle(p); !h.viewerWith(handle, acc).canWrite(ws) {
				gone[handle] = true
			}
		}
		if len(gone) == 0 {
			continue
		}
		to := h.recipientIn(acc, ws, preferred)
		name := ""
		if to != "" {
			name = names(to)
		}
		var handed []factory.WorkstreamTask
		err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
			kept, err := tw.Tasks(id)
			if err != nil {
				return err
			}
			for _, t := range kept {
				if only != nil && !only(t) {
					continue
				}
				next, events, changed := factory.HandOn(t, gone, to, name, by, h.newTaskID("te_"), now)
				if !changed {
					continue
				}
				// A kept row is already a task or a Factory task's overlay: it is
				// put back as it was read, under its own rev.
				if err := tw.Put(next, t.Rev); err != nil {
					return err
				}
				if err := tw.Append(id, events...); err != nil {
					return err
				}
				handed = append(handed, next)
			}
			return nil
		})
		if err != nil {
			failed = append(failed, err)
			continue
		}
		h.publishTasks(ws, author, handed...)
	}
	return errors.Join(failed...)
}

// accessExpiryBy says a hand-off was the server's, when a grant ran out: the
// organization's system principal, as on a grant its policy made.
var accessExpiryBy = factory.TaskEventBy{Kind: factory.TaskBySystem, ID: "organization", Name: "Access expiry"}

// fallbackOf is who takes the open work of someone who can no longer edit ws:
// the rules' fallback, else the steward.
func fallbackOf(ws factory.OrgWorkstream) string {
	if rules := ws.RulesOrDefault(); rules.Fallback != nil && rules.Fallback.ID != "" {
		return rules.Fallback.ID
	}
	return ws.StewardHandle()
}

// recipientIn is who takes the open work people lost in ws: preferred (the
// remover), else ws's own fallback, else its steward, else its owner, the
// first of them who can edit ws as acc decides now; "" when none can.
//
// NEVER HAND WORK TO SOMEONE WHO CANNOT OPEN IT. Each workstream is asked on
// its own: a fallback who lost the same grant as the leaver, or who can edit
// the project around this one and not this one, is passed over, and a project
// inside another uses its own fallback, not the outer one's. The test is the
// one that decides who lost the work, so a recipient is never one of them.
func (h *Handler) recipientIn(acc *Access, ws factory.OrgWorkstream, preferred string) string {
	candidates := []string{preferred}
	if rules := ws.RulesOrDefault(); rules.Fallback != nil {
		candidates = append(candidates, rules.Fallback.ID)
	}
	candidates = append(candidates, ws.StewardHandle())
	if ws.Owner.Kind == factory.ShareToPerson {
		candidates = append(candidates, ws.Owner.ID)
	}
	for _, c := range candidates {
		handle := factory.NormalizeHandle(c)
		if handle != "" && !factory.InvitedPerson(handle) && h.viewerWith(handle, acc).canWrite(ws) {
			return handle
		}
	}
	return ""
}

// LOSING A GRANT IS LOSING THE WORK, AS LOSING A SHARE IS. A grant on a
// project gives edit there and in every project inside it. When one goes,
// removed by someone or past its end, the people it reached are asked again,
// project by project, as a share's people are when they leave it: whoever can
// no longer edit hands their open tasks on; whoever still can, through a
// share, another grant to them, their team or the whole organization, or one
// on the project around it, keeps them.

// handTasksOnGrantsGone reconciles the open tasks under each project grant in
// gone, and in each project inside it, as acc decides now. remover is who
// removed them; in each project their tasks go to the remover when the
// remover can still edit it, else to that project's own fallback, steward or
// owner, whoever can ([Handler.recipientIn]). A lapse has no remover: the
// system hands them on.
func (h *Handler) handTasksOnGrantsGone(acc *Access, gone []acl.Grant, remover string) error {
	if h.config.Store == nil || len(gone) == 0 {
		return nil
	}
	policy := acc.rules()
	reached := map[string]map[string]bool{}
	var order []string
	for _, g := range gone {
		if canonicalGrantRef(g.Resource).Kind != ItemWorkstream {
			continue
		}
		// A grant below edit never let anyone keep a task, so its going takes
		// nothing from anyone.
		if role, ok := policy.Role(g.Role); !ok || !slices.Contains(role.Verbs, acl.VerbEdit) {
			continue
		}
		if reached[g.Resource.ID] == nil {
			reached[g.Resource.ID] = map[string]bool{}
			order = append(order, g.Resource.ID)
		}
		for _, handle := range h.peopleReachedBy(g.Subject) {
			reached[g.Resource.ID][handle] = true
		}
	}
	if len(order) == 0 {
		return nil
	}
	all, err := h.config.Store.Workstreams()
	if err != nil {
		return err
	}
	by := accessExpiryBy
	if remover = factory.NormalizeHandle(remover); remover != "" {
		by = factory.TaskEventBy{Kind: factory.TaskByPerson, ID: remover, Name: h.personNames()(remover)}
	}
	var failed []error
	for _, id := range order {
		_, ok := all[id]
		if !ok || len(reached[id]) == 0 {
			continue
		}
		people := slices.Sorted(maps.Keys(reached[id]))
		ids := append([]string{id}, factory.ChildrenOf(all, id)...)
		if err := h.handTasksAway(acc, ids, people, remover, by, nil); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// peopleReachedBy is the members a grant's subject names now: the person, the
// team's members, or every member for the whole organization (a guest is not
// one of those).
func (h *Handler) peopleReachedBy(s acl.Subject) []string {
	switch s.Kind {
	case factory.ShareToPerson:
		return []string{factory.NormalizeHandle(s.ID)}
	case factory.ShareToTeam:
		return h.Membership().Members(s.ID)
	case "org":
		var out []string
		for _, m := range h.memberList() {
			if handle := factory.NormalizeHandle(m.Handle); handle != "" && !h.isGuest(handle) {
				out = append(out, handle)
			}
		}
		return out
	}
	return nil
}

// flagTasksOfFile flags the running tasks that read f (its used_by) after
// its contents changed. Read on the server's own authority: the person who
// changed the file need not see every task that read it.
func (h *Handler) flagTasksOfFile(r *http.Request, ws factory.OrgWorkstream, f factory.WorkstreamFile, by string) {
	if h.config.Store == nil || len(f.UsedBy) == 0 {
		return
	}
	used := map[string]bool{}
	for _, id := range f.UsedBy {
		used[id] = true
	}
	jobs, err := h.workstreamJobs(r, ws)
	if err != nil {
		return
	}
	who := factory.TaskEventBy{Kind: factory.TaskByPerson, ID: by, Name: by}
	now := h.clock()
	var flagged []factory.WorkstreamTask
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		all, err := readTasksIn(tw, ws, jobs)
		if err != nil {
			return err
		}
		for _, t := range all {
			if !used[t.ID] {
				continue
			}
			next, events, changed := factory.FlagForFile(t, f.Name, who, h.newTaskID("te_"), now)
			if !changed {
				continue
			}
			if next.Rev != t.Rev {
				if err := keepTask(tw, next, t.Rev); err != nil {
					return err
				}
				flagged = append(flagged, next)
			}
			if err := tw.Append(ws.ID, events...); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		h.publishTasks(ws, by, flagged...)
	}
}
