package serve

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// guarded reads an optional expect and refuses a stale one before the verb runs.
// Verbs that read a body of their own decode expect themselves.
func (h *Handler) guarded(verb string, action jobAction) jobAction {
	return func(w http.ResponseWriter, r *http.Request, it factory.Item) {
		var body struct {
			Expect *api.Expect `json:"expect,omitempty"`
		}
		if !h.decode(w, r, &body, true) || !h.fresh(w, r, it, verb, body.Expect) {
			return
		}
		action(w, r, it)
	}
}

// withVersion stamps the store's document revision onto the job the page
// reads. A handler with no store leaves it zero, and the field stays off the wire.
func (h *Handler) withVersion(job api.Job) api.Job {
	return h.withVersionKept(job, h.retention(), nil)
}

// retention is how long a finished job stays on the page. A response that
// lists many jobs reads it once and hands it to [Handler.withVersionKept].
func (h *Handler) retention() time.Duration {
	if h.config.ServedBy == "app" {
		return time.Duration(config.AppFactoryDoneDaysAt(h.config.ProfileDir)) * 24 * time.Hour
	}
	return api.RunningRetention
}

// withVersionKept is [Handler.withVersion] with the retention already read.
// EVERY JOB ANSWER CARRIES ITS WAITING_ON here, the queue's rows as much as the
// single-job read, because a page that reads waits off the queue takes an
// absent waiting_on for a job already released. byID is the factory's jobs
// already in hand, so a list answer does not read the store once per wait;
// nil reads each job it waits on from the store.
func (h *Handler) withVersionKept(job api.Job, retention time.Duration, byID map[int]factory.Item) api.Job {
	api.AreaIn(&job, h.areas.declared())
	h.waitingOn(&job, byID)
	job.Display = api.DisplayForRetention(job, h.clock(), retention)
	if h.config.Store == nil || job.ID == 0 {
		return job
	}
	rev, err := h.config.Store.Revision(job.ID)
	if err != nil || rev == 0 {
		return job
	}
	job.Version = rev
	return job
}

// fresh is true when expect is absent or still matches the job. A mismatch
// is the page the person was looking at, not the job as it is now.
func (h *Handler) fresh(w http.ResponseWriter, r *http.Request, it factory.Item, verb string, exp *api.Expect) bool {
	// Pause and Resume keep their intent after progress; their doors refuse ended jobs.
	if verb == "pause" || verb == "resume" {
		return true
	}
	// Stop expresses the same intent after any progress on an active run.
	if exp == nil || ((verb == "stop" || verb == "step_stop") && (factory.UnderWay(it) || it.State == factory.StateRunning)) {
		return true
	}
	job := h.withVersion(api.FromItem(it))
	step := ""
	if job.Step != nil {
		step = job.Step.Name
	}
	versionStale := false
	if exp.Version != nil && (h.config.Store == nil || !bookkeepingAction(verb)) {
		versionStale = *exp.Version != job.Version
	} else if exp.Version != nil {
		err := h.config.Store.CheckActionExpected(it.ID, *exp.Version)
		var stale *store.StaleError
		if err != nil && !errors.As(err, &stale) {
			h.failed(w, err)
			return false
		}
		versionStale = err != nil
	}
	// A PRESS THAT READ THE JOB AS IT WAS SHOWN IS NOT STALE. A stop its main
	// agent holds is shown to a reader as a job at work
	// ([Handler.presentHold]), so that state is taken beside the stored one.
	shown := job
	h.presentHold(&shown)
	stale := (exp.State != "" && exp.State != job.State && exp.State != shown.State) ||
		(exp.Step != "" && exp.Step != step) ||
		versionStale
	if !stale {
		return true
	}
	h.moved(w, r, it, job, verb)
	return false
}

// bookkeepingAction opts only job controls into action revision history.
// Approval, publication and plan revision always require the exact version.
func bookkeepingAction(verb string) bool {
	switch verb {
	case "control", "step_rerun", "step_stop", "stop", "request_changes", "accept_step":
		return true
	default:
		return false
	}
}

// moved answers a stale expect. The sentence is the one the page can show:
// already approved, already taken, or the job moved on while you looked.
func (h *Handler) moved(w http.ResponseWriter, r *http.Request, it factory.Item, job api.Job, verb string) {
	sentence := "job moved on while you looked"
	var by string
	var at *time.Time
	switch {
	case verb == "merge":
		sentence = "The job changed. Review the pull request again before merging."
	case verb == "take" && it.Person() != "":
		sentence = "already taken by @" + it.Person()
		by = "@" + it.Person()
		h.takenConflict(w, r, it, sentence, "stale", job.State)
		return
	case job.State == api.StateDone || it.Publishing || it.State == factory.StateShipped:
		var eventID, commit string
		sentence, by, at, eventID, commit = h.approvedSentence(r, it)
		h.writeRefusal(w, http.StatusConflict, refusalBody{
			Error: sentence, Reason: "stale", By: by, At: at, NowState: job.State,
			ApprovedBy: by, Event: eventID, Commit: commit,
		})
		return
	default:
		if p := it.Person(); p != "" {
			by = "@" + p
		}
		if !it.Changed.IsZero() {
			stamp := it.Changed.UTC()
			at = &stamp
		}
	}
	h.refuse(w, http.StatusConflict, sentence, "stale", by, at, job.State)
}

func (h *Handler) approvedSentence(r *http.Request, it factory.Item) (string, string, *time.Time, string, string) {
	handle, eventID, commit, when, ok := h.latestApproval(r.Context(), it.ID)
	if !ok {
		handle = it.Person()
		when = it.Changed
		commit = it.HeadCommit
	}
	if ok && handle == "" {
		if when.IsZero() {
			return "approved automatically", "", nil, eventID, commit
		}
		stamp := when.UTC()
		return "approved automatically at " + stamp.Format("15:04"), "", &stamp, eventID, commit
	}
	if handle == "" {
		handle = "someone"
	}
	by := "@" + handle
	if when.IsZero() {
		return "already approved by " + by, by, nil, eventID, commit
	}
	stamp := when.UTC()
	return fmt.Sprintf("already approved by %s at %s", by, stamp.Format("15:04")), by, &stamp, eventID, commit
}

func (h *Handler) latestApproval(ctx context.Context, id int) (handle, eventID, commit string, when time.Time, ok bool) {
	if h.config.Record == nil {
		return "", "", "", time.Time{}, false
	}
	events, err := h.config.Record.Since(ctx, time.Time{})
	if err != nil {
		return "", "", "", time.Time{}, false
	}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Job == id && e.Kind == record.Approved {
			return e.Handle, e.ID, e.Commit, e.At, true
		}
	}
	return "", "", "", time.Time{}, false
}

type refusalBody struct {
	UnshownClaims []string    `json:"unshown_claims,omitempty"`
	Factory       api.Factory `json:"factory"`
	Error         string      `json:"error"`
	Reason        string      `json:"reason,omitempty"`
	By            string      `json:"by,omitempty"`
	At            *time.Time  `json:"at,omitempty"`
	NowState      string      `json:"now_state,omitempty"`
	Taker         string      `json:"taker,omitempty"`
	Machine       string      `json:"machine,omitempty"`
	ApprovedBy    string      `json:"approved_by,omitempty"`
	Event         string      `json:"event,omitempty"`
	Commit        string      `json:"commit,omitempty"`
	CurrentCommit string      `json:"current_commit,omitempty"`
	HeadCommit    string      `json:"head_commit,omitempty"`
	JobPerson     string      `json:"job_person,omitempty"`
	// Action is the one action a step_up_required refusal wants confirmed.
	Action *api.StepUpAction `json:"action,omitempty"`
	// Outcome is set only by the issue comment route ([api.CommentRefused]).
	Outcome   string `json:"outcome,omitempty"`
	RequestID string `json:"request_id"`
}

func (h *Handler) refuse(w http.ResponseWriter, status int, words, reason, by string, at *time.Time, nowState string) {
	h.writeRefusal(w, status, refusalBody{Error: words, Reason: reason, By: by, At: at, NowState: nowState})
}

func (h *Handler) refuseApproval(w http.ResponseWriter, err error, state string) {
	body := refusalBody{Error: err.Error(), Reason: "conflict", NowState: state}
	var claims *run.UnshownClaimsError
	if errors.As(err, &claims) {
		for _, claim := range claims.Claims {
			body.UnshownClaims = append(body.UnshownClaims, claim.Text)
		}
	}
	h.writeRefusal(w, http.StatusConflict, body)
}

func (h *Handler) writeRefusal(w http.ResponseWriter, status int, body refusalBody) {
	body.Factory = h.factory
	if body.RequestID == "" {
		body.RequestID = requestID()
	}
	h.write(w, status, body)
}

// notJobPerson is the who-may-act refusal. job_person is who may, with @.
func (h *Handler) notJobPerson(w http.ResponseWriter, it factory.Item, who string) {
	state := ""
	if it.ID != 0 {
		state = h.withVersion(api.FromItem(it)).State
	}
	h.writeRefusal(w, http.StatusForbidden, refusalBody{
		Error: "only @" + who + " can do this", Reason: factory.ReasonNotJobPerson,
		JobPerson: "@" + who, NowState: state,
	})
}

// takenConflict names who holds the job, when, and the machine when one is known.
func (h *Handler) takenConflict(w http.ResponseWriter, r *http.Request, it factory.Item, sentence, reason, state string) {
	who := it.Person()
	by := ""
	if who != "" {
		by = "@" + who
	}
	var at *time.Time
	// The machine is named only to the person it belongs to (FS0/FS15 privacy).
	caller := h.machineViewer(r)
	solo := h.mode() == api.FactorySolo
	machine := ""
	if solo || h.callersOnlyMachine(caller, it.WorktreeMachine) {
		machine = it.WorktreeMachine
	}
	if held, ok := h.holdOf(it.ID); ok {
		if !held.Since.IsZero() {
			stamp := held.Since.UTC()
			at = &stamp
		}
		if held.Machine != "" && (solo || (caller != "" && caller == factory.NormalizeHandle(held.Handle))) {
			machine = held.Machine
		}
	}
	if at == nil && !it.Changed.IsZero() {
		stamp := it.Changed.UTC()
		at = &stamp
	}
	h.writeRefusal(w, http.StatusConflict, refusalBody{
		Error: sentence, Reason: reason, By: by, At: at, NowState: state, Taker: by, Machine: machine,
	})
}

func (h *Handler) holdOf(id int) (lease.Lease, bool) {
	if h.workers == nil || h.workers.desk == nil {
		return lease.Lease{}, false
	}
	rows, err := h.workers.desk.Live()
	if err != nil {
		return lease.Lease{}, false
	}
	for _, row := range rows {
		if row.Job == id {
			return row, true
		}
	}
	return lease.Lease{}, false
}

// onlyOwner runs the verb when the caller is the job's person, or the job
// has no person yet. Otherwise the answer is 403 not_job_person.
func (h *Handler) onlyOwner(action jobAction) jobAction {
	return func(w http.ResponseWriter, r *http.Request, it factory.Item) {
		if !h.owns(w, r, it) {
			return
		}
		action(w, r, it)
	}
}

// owns is true when the job has no person yet, or the caller is that person.
func (h *Handler) owns(w http.ResponseWriter, r *http.Request, it factory.Item) bool {
	if h.mode() == api.FactorySolo {
		return true
	}
	who := it.Person()
	if who == "" {
		return true
	}
	handle, err := h.callerHandle(r)
	if h.failed(w, err) {
		return false
	}
	if factory.NormalizeHandle(handle) == who {
		return true
	}
	h.notJobPerson(w, it, who)
	return false
}

func reasonFor(status int) string {
	switch status {
	case http.StatusForbidden:
		return "not_allowed"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusUnprocessableEntity:
		return "bad_input"
	default:
		return ""
	}
}

// classify turns a door's error into a status a person can tell apart from a
// crash. Unknown errors stay 500 and carry no reason.
func classify(err error) (int, string) {
	var mergeRefusal factory.MergeRefusal
	if errors.As(err, &mergeRefusal) {
		return http.StatusConflict, "merge_refused"
	}
	var closeRefusal lease.CloseRefusal
	if errors.As(err, &closeRefusal) {
		return http.StatusConflict, "conflict"
	}
	var stepRefusal run.StepControlRefusal
	var editRefusal factory.EditRefusal
	var planRefusal run.PlanRevisionRefusal
	var writeRefusal run.WriteAccessRefusal
	if errors.As(err, &stepRefusal) || errors.As(err, &editRefusal) || errors.As(err, &planRefusal) || errors.As(err, &writeRefusal) {
		return http.StatusConflict, "conflict"
	}
	var stale *store.StaleError
	if errors.As(err, &stale) {
		return http.StatusConflict, "stale"
	}
	// A start whose repository cannot be checked out here is a refusal with
	// its own reason wherever it surfaces (startJob asks first; a Launch
	// another door reaches says the same).
	// A member's read refused for want of their own GitHub access is the
	// github_access ask in words, never the server's connection missing.
	var noAccess factory.NeedsGitHubAccess
	if errors.As(err, &noAccess) {
		return http.StatusConflict, api.ReasonGitHubAccess
	}
	var needs factory.NeedsCheckout
	if errors.As(err, &needs) {
		return http.StatusConflict, api.ReasonNeedsCheckout
	}
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, fs.ErrPermission), errors.Is(err, store.ErrOrgTeamResourceDenied):
		return http.StatusForbidden, "not_allowed"
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, ""
	case errors.Is(err, context.Canceled):
		return http.StatusRequestTimeout, ""
	case errors.Is(err, run.ErrAlreadyRunning), errors.Is(err, factory.ErrPersonStopped), errors.Is(err, factory.ErrNoRepo):
		return http.StatusConflict, "conflict"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "a stranger's work"):
		return http.StatusForbidden, "not_allowed"
	case strings.Contains(msg, "say what to prove"):
		return http.StatusUnprocessableEntity, "bad_input"
	case conflictSentence(msg):
		return http.StatusConflict, "conflict"
	default:
		return http.StatusInternalServerError, ""
	}
}

func conflictSentence(msg string) bool {
	for _, part := range []string{
		factory.DroppedRefusal,
		"is not running",
		"is not paused",
		"is not waiting",
		"has not landed",
		"has landed",
		"has shipped",
		"claim not shown",
		"claims not shown",
		"not waiting for approval",
		"already running",
		"no longer running",
		"no longer asking",
	} {
		if strings.Contains(msg, part) {
			return true
		}
	}
	return false
}
