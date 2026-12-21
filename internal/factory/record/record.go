// Package record keeps the factory's durable account of human decisions and
// outward actions, so publishing can cite consent rather than infer it.
package record

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/factory/publish"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/filelock"
)

const (
	StepEdited           = "step_edited"
	ContextSet           = "context_set"
	StepStopped          = "step_stopped"
	StepRerun            = "step_rerun"
	HandOffNotNow        = "hand_off_not_now"
	Dismissed            = "dismissed"
	Assigned             = "assigned"
	Unassigned           = "unassigned"
	Nudged               = "nudged"
	PriorityChanged      = "priority_changed"
	BudgetRaised         = "budget_raised"
	BudgetChanged        = "budget_changed"
	StopAfterStepChanged = "stop_after_step_changed"
	// StepReapproved is the owner accepting again a step the job landed
	// with an acceptance that named nobody (factory.ReapproveStep).
	StepReapproved = "step_reapproved"
	Undone         = "undone"
	Started        = "started"
	RunAsNew       = "run_as_new"
	// Held is a person keeping a queued job from starting; Resumed is the
	// same person, or another owner, letting it go on.
	Held        = "held"
	Resumed     = "resumed"
	Stopped     = "stopped"
	AutoStarted = "auto_started"
	AskedFirst  = "asked_first"
	// Routed is the factory's routing table acting on a job without starting
	// or holding it: a rule that filed it in Backlog, a rule that now matches
	// in place of the one that routed it, or a rule that matched and could
	// not be applied. Detail is the sentence a person reads.
	Routed = "routed"
	// RepoSet is a person giving a job that never ran its repository
	// (factory.job_set_repo). Detail names the repository.
	RepoSet       = "repo_set"
	Approved      = "approved"
	Answered      = "answered"
	Posted        = "posted"
	Took          = "took"
	Dropped       = "dropped"
	ClosedLocally = "closed_locally"
	// Released is un-take: the person who took the job let it go. It does not
	// withdraw an approval the way a drop does.
	Released       = "released"
	RequestChanges = "request_changes"
	// Tasked is an extra task sent into a job's checkout (factory's task.go),
	// by its person or, with an agent as the actor, by its main agent.
	Tasked = "tasked"
	// PRMerged and PRClosed are observed by a runner or by polling. Only
	// GitHub can name the account that performed the merge (Handle).
	PRMerged = "pr_merged"
	// PRReady records a person marking the job's draft ready for review.
	PRReady  = "pr_ready"
	PRClosed = "pr_closed"
	// PRActed is a public act carried out on the job's pull request with its
	// person's GitHub sign-in (factory.PublicAct): Verb says which, Detail
	// what and where, and Actor who said yes, the person or, in Auto, the
	// job's manager. ActsApproved and ActsDeclined are the person's one
	// answer to the acts that waited for them.
	PRActed      = "pr_acted"
	ActsApproved = "acts_approved"
	ActsDeclined = "acts_declined"
	// Restored is a person bringing a dropped job back to Backlog.
	Restored = "restored"
	// SourceClosed is a poll or start finding that the source issue or pull
	// request ended on GitHub. Its verb says closed or merged.
	SourceClosed = "source_closed"
	// MergeAsked records a person's reviewed target and head.
	// MergeQueued records the handoff of that confirmation to the runner.
	// MergeRefused a merge the gate or the forge refused, with the words.
	MergeAsked   = "merge_asked"
	MergeQueued  = "merge_queued"
	MergeRefused = "merge_refused"
	// StepFailed is a step that errored. It is not a person's decision. The
	// detail is code, step and next, so the audit can show what happened.
	StepFailed         = "step_failed"
	RunnerAdded        = "runner_added"
	RunnerChanged      = "runner_changed"
	ReposChanged       = "repos_changed"
	LinkCreated        = "link_created"
	LinkRevoked        = "link_revoked"
	SessionsRevoked    = "sessions_revoked"
	OperatorClaimed    = "operator_claimed"
	GitHubGranted      = "github_granted"
	GitHubDisconnected = "github_disconnected"
	// AccountChanged is a password account's life: signed up, signed in, a
	// run of refused sign-ins, a changed password, a reset link made or used,
	// a passkey added or removed, a passkey counter that went backwards.
	// Its Object is "person:<handle>"; its Detail never carries a secret.
	AccountChanged = "account_changed"
	// The organization's own changes, each with Job 0 and an Object naming
	// what changed: "team:<id>", "workstream:<id>", "policy:<group>", or
	// "factory" for the factory-wide rules, routes, spending and settings.
	// The verb is chosen by the writer from [OrgVerbs]; the actor is always
	// the signed-in person the server resolved, never a field a client sent.
	TeamChanged           = "team_changed"
	WorkstreamChanged     = "workstream_changed"
	PolicyChanged         = "policy_changed"
	RulesChanged          = "rules_changed"
	RoutesChanged         = "routes_changed"
	SpendingChanged       = "spending_changed"
	SettingsChanged       = "settings_changed"
	OrgPolicyChanged      = "org_policy_changed"
	ResourceAccessChanged = "resource_access_changed"
	// AgentChanged is an agent's place on the organization's list (factory
	// org_agent.go). Its Object is "agent:<id>" and it never names the agent:
	// every member reads the record.
	AgentChanged = "agent_changed"
	// LibraryChanged is a page of the organization's Library added, changed
	// or removed (factory org_library.go). Its Object is "library:<id>".
	LibraryChanged = "library_changed"
	// PipelinesChanged is the operator replacing the factory's pipeline
	// library (serve library.go). Its Object is "factory" and its Detail
	// names the pipelines added and removed: "added a, b; removed c".
	PipelinesChanged = "pipelines_changed"
)

// orgKinds are the organization change kinds; none of them names a job.
var orgKinds = map[string]bool{TeamChanged: true, WorkstreamChanged: true, PolicyChanged: true,
	RulesChanged: true, RoutesChanged: true, SpendingChanged: true, SettingsChanged: true, AgentChanged: true, LibraryChanged: true, OrgPolicyChanged: true, ResourceAccessChanged: true,
	PipelinesChanged: true}

// OrgVerbs are the words an organization change may read as, by kind. They
// are what a person reads in an activity list, so each is plain words.
var OrgVerbs = map[string][]string{
	TeamChanged: {"created team", "renamed team", "deleted team", "added to team", "removed from team", "set team lead", "set team intake", "changed team details"},
	WorkstreamChanged: {"created workstream", "imported workstream", "changed workstream", "archived workstream",
		"unarchived workstream", "reopened workstream", "deleted workstream", "changed owner", "changed sharing",
		"added page", "changed page", "removed page", "restored page", "changed plan",
		"renamed page", "moved page", "raised page format", "added job", "removed job", "added wake", "changed wake",
		"added suggestion", "changed suggestion", "set budget", "posted spend",
		"added agent", "removed agent",
		"undid automation creation", "undid project creation", "undid external creation", "undid document creation",
		"changed agent read scope", "paused project agent", "resumed project agent",
		"set monthly spending cap", "applied project template", "model quote overrun",
		"kept decision", "withdrew decision", "changed decision", "added a view",
		"folded workstream", "undid folding workstream",
		"set Factory merge policy", "set Factory proof recipients",
		"added automation", "edited automation", "changed automation trust",
		"switched off automation", "switched on automation", "removed automation", "automation ran",
		"paused automation after failed or turned-down runs in a row",
		"added file", "changed file", "renamed file", "moved files", "moved files out", "received files",
		"deleted file", "restored file",
		"added task", "changed task", "started tasks", "answered task"},
	PolicyChanged:   {"changed go-aheads"},
	RulesChanged:    {"changed rules"},
	RoutesChanged:   {"changed routing"},
	SpendingChanged: {"changed spending defaults", "set space limit", "set organization monthly cap"},
	SettingsChanged: {"changed settings", "set model key", "removed model key",
		"set the organization up", "set the organization up by hand", "named the organization",
		"described the organization", "Afi set-up spend"},
	OrgPolicyChanged:      {"org policy changed"},
	ResourceAccessChanged: {"shared", "removed access", "moved", "filed in a project", "taken out of a project"},
	AgentChanged:          {"asked for org agent", "approved org agent", "declined org agent", "added org agent", "removed org agent"},
	LibraryChanged:        {"added library page", "changed library page", "removed library page"},
	PipelinesChanged:      {"changed pipelines"},
}

// IsOrgKind is whether kind is one of the organization's own changes.
// Activity from older versions still has the original wording on disk.
var legacyAutomationVerb = strings.NewReplacer("standing order", "automation", "undid order creation", "undid automation creation")

func IsOrgKind(kind string) bool { return orgKinds[kind] }

// Event is the persisted and wire shape; approval receipts use these exact ids.
// Actor identifies the source of an event independently of its display name.
// ActorComputer marks an approval made by the person at a Personal
// factory's own computer while no forge is connected: a Manual folder job's
// proof approval, the one approval that names no forge login. It lands that
// job on its local branch, and no publish door accepts it.
const ActorComputer = "computer"

type Actor struct {
	Kind     string `json:"kind"`
	Name     string `json:"name,omitempty"`
	Operator bool   `json:"operator,omitempty"`
}

// Event keeps both the stable receipt fields and S2 Activity fields.
type Event struct {
	Actor  Actor     `json:"actor"`
	Verb   string    `json:"verb"`
	Object string    `json:"object"`
	Rule   string    `json:"rule,omitempty"`
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Job    int       `json:"job"`
	Handle string    `json:"handle"`
	Cost   float64   `json:"cost"`
	Detail string    `json:"detail"`
	Commit string    `json:"commit,omitempty"`
}

// Options lets tests advance time without waiting on the wall clock.
type Options struct{ Now func() time.Time }

// Record holds no open files or cached history, so separate servers share truth.
type Record struct {
	root string
	now  func() time.Time
}

func Open(st *store.Store, options Options) (*Record, error) {
	if st == nil || st.Root() == "" {
		return nil, errors.New("factory record: no store")
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Record{root: st.Root(), now: options.Now}, nil
}

// Root is where this record and its bounded live replay are persisted.
func (r *Record) Root() string {
	if r == nil {
		return ""
	}
	return r.root
}

// Append mints identity and time here, never from an agent's reported fields.
// SYNC BEFORE CONSENT: a returned receipt must already be on disk.
func (r *Record) Append(ctx context.Context, event Event) (Event, error) {
	return r.append(ctx, event, false)
}

// AppendOnce records a uniquely identified action whose caller may recover.
// Only use it where the event's kind, verb, job, object, actor handle and
// detail identify one action for the life of the record.
func (r *Record) AppendOnce(ctx context.Context, event Event) (Event, error) {
	return r.append(ctx, event, true)
}

func (r *Record) append(ctx context.Context, event Event, once bool) (Event, error) {
	// An approval without a handle must explicitly name the factory as actor.
	if event.Kind == Approved && factory.NormalizeHandle(event.Handle) == "" && event.Actor.Kind != "factory" && event.Actor.Kind != ActorComputer {
		return Event{}, errors.New("factory record: approval requires a forge handle")
	}
	enrich(&event)
	if err := validate(event); err != nil {
		return Event{}, err
	}
	event.Handle = factory.NormalizeHandle(event.Handle)
	err := r.locked(ctx, true, func() error {
		events, err := r.read(ctx)
		if err != nil {
			return err
		}
		if once {
			for _, old := range events {
				if old.Kind == event.Kind && old.Verb == event.Verb && old.Job == event.Job &&
					old.Object == event.Object && old.Handle == event.Handle && old.Detail == event.Detail {
					event = old
					return nil
				}
			}
		}
		event.ID, err = mint(events)
		if err != nil {
			return err
		}
		event.At = r.now().UTC()
		data, err := json.Marshal(event)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(r.path(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err = f.Write(append(data, '\n')); err != nil {
			return err
		}
		if err = f.Sync(); err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		// The policy route publishes one batch after the policy is saved.
		if event.Kind == OrgPolicyChanged {
			return nil
		}
		// Accepted decisions reach open pages even when they do not rewrite a job.
		kind := ""
		switch event.Kind {
		case Approved:
			kind = "approved"
		case Took:
			kind = "taken"
		case Nudged:
			kind = "nudged"
		}
		notifications := []live.Event{live.New("activity", event.Job, event)}
		if kind != "" {
			notifications = append(notifications, live.New(kind, event.Job, live.Payload{Job: event.Job, By: event.Handle}))
		}
		return live.Append(r.root, notifications...)
	})
	if err != nil {
		return Event{}, err
	}
	return event, nil
}

func validate(e Event) error {
	if orgKinds[e.Kind] {
		return validateOrg(e)
	}
	switch e.Kind {
	case ContextSet:
	case Tasked:
	case RunAsNew, StopAfterStepChanged, StepReapproved, StepEdited, StepStopped, StepRerun, HandOffNotNow, Dismissed, Assigned, Unassigned, Nudged, PriorityChanged, BudgetRaised, BudgetChanged, Undone, Started, Held, Resumed, Stopped, AutoStarted, AskedFirst, Routed, RepoSet, Approved, Answered, Posted, Took, Dropped, ClosedLocally, Restored, Released, RequestChanges, PRMerged, PRClosed, SourceClosed, MergeAsked, MergeQueued, MergeRefused, StepFailed, RunnerAdded, RunnerChanged, ReposChanged, LinkCreated, LinkRevoked, SessionsRevoked, OperatorClaimed, GitHubGranted, GitHubDisconnected, AccountChanged, PRReady, PRActed, ActsApproved, ActsDeclined:
	default:
		return fmt.Errorf("factory record: unknown event kind %q", e.Kind)
	}
	switch e.Actor.Kind {
	case "person", "agent", "factory":
	case ActorComputer:
		// THIS COMPUTER ONLY APPROVES, AND NAMES NOBODY: it is the mark that
		// keeps the approval off every publish door, so it carries no login.
		if e.Kind != Approved || factory.NormalizeHandle(e.Handle) != "" {
			return errors.New("factory record: only an approval names this computer, and it names no forge login")
		}
	default:
		return errors.New("factory record: actor must be person, agent, factory or computer")
	}
	switch e.Verb {
	case "set context":
	case "sent a task":
	case "ran as new", "edited steps", "reran step", "put away hand-off", "started", "held", "resumed", "stopped", "asked", "approved", "answered", "published", "assigned", "dropped", "brought back", "unassigned", "requested changes", "merged", "closed", "closed locally", "pressed merge", "sent merge", "refused merge", "failed", "added runner", "changed runner", "connected repo", "disconnected repo", "created access link", "revoked access link", "revoked sessions", "dismissed", "nudged", "changed priority", "raised budget", "changed budget", "changed spending stop", "approved an acceptance again", "undone", "claimed factory", "granted GitHub read access", "disconnected GitHub read access", "signed up", "signed in", "refused sign-ins", "changed password", "made password reset link", "reset password", "changed role", "added passkey", "removed passkey", "passkey counter went backwards", "marked ready for review", "routed", "set repository",
		"edited pull request", "changed base", "replied", "commented", "resolved review thread", "asked for review", "reran checks", "approved public acts", "declined public acts":
	default:
		return errors.New("factory record: unknown Activity verb")
	}
	if e.Commit != "" && !publish.ValidCommit(e.Commit) {
		return errors.New("factory record: approval requires a full commit SHA")
	}
	if e.Job <= 0 && e.Kind != RunnerAdded && e.Kind != RunnerChanged && e.Kind != ReposChanged && e.Kind != LinkCreated && e.Kind != LinkRevoked && e.Kind != SessionsRevoked && e.Kind != OperatorClaimed && e.Kind != GitHubGranted && e.Kind != GitHubDisconnected && e.Kind != AccountChanged {
		return errors.New("factory record: job must be positive")
	}
	if e.Cost < 0 {
		return errors.New("factory record: cost must not be negative")
	}
	handle := factory.NormalizeHandle(e.Handle)
	if e.Kind == Approved && handle == "" && e.Actor.Kind != "factory" && e.Actor.Kind != ActorComputer {
		return errors.New("factory record: approval requires a forge handle")
	}
	for _, c := range handle {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return errors.New("factory record: invalid forge handle")
		}
	}
	return nil
}

// validateOrg checks an organization change: a known verb for its kind, an
// object, no job, and a person who made it.
func validateOrg(e Event) error {
	known := false
	for _, v := range OrgVerbs[e.Kind] {
		known = known || v == e.Verb
	}
	if !known {
		return fmt.Errorf("factory record: %q is not a verb of %s", e.Verb, e.Kind)
	}
	if e.Job != 0 || e.Object == "" {
		return errors.New("factory record: an organization change names an object and no job")
	}
	if e.Actor.Kind != "person" {
		return errors.New("factory record: an organization change is made by a person")
	}
	for _, c := range factory.NormalizeHandle(e.Handle) {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return errors.New("factory record: invalid forge handle")
		}
	}
	return nil
}

func mint(events []Event) (string, error) {
	used := make(map[string]bool, len(events))
	for _, event := range events {
		used[event.ID] = true
	}
	for {
		var bits [4]byte
		if _, err := rand.Read(bits[:]); err != nil {
			return "", err
		}
		id := "evt_" + hex.EncodeToString(bits[:])
		if !used[id] {
			return id, nil
		}
	}
}

// Since returns events strictly after the supplied instant in append order.
func (r *Record) Since(ctx context.Context, since time.Time) ([]Event, error) {
	out := []Event{}
	err := r.locked(ctx, false, func() error {
		events, err := r.read(ctx)
		if err != nil {
			return err
		}
		for _, event := range events {
			if since.IsZero() || event.At.After(since) {
				event.Verb = legacyAutomationVerb.Replace(event.Verb)
				out = append(out, event)
			}
		}
		return nil
	})
	return out, err
}

// Trailer reads the most recent consent for this job. A fresh run, a drop or
// requested changes withdraws it, so another job or an earlier run cannot attest.
func (r *Record) Trailer(ctx context.Context, id int) (string, error) {
	st, err := store.Open(r.root)
	if err != nil {
		return "", err
	}
	// Consent is read inside job mutations; author hydration would write
	// through the same item lock that the caller already holds.
	it, err := st.GetSaved(id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	return r.TrailerFor(ctx, id, it.HeadCommit)
}

// TrailerFor refuses consent for a different commit, including older unbound
// receipts when the job now carries a head.
func (r *Record) TrailerFor(ctx context.Context, id int, commit string) (string, error) {
	events, err := r.Since(ctx, time.Time{})
	if err != nil {
		return "", err
	}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Job != id {
			continue
		}
		switch e.Kind {
		case Approved:
			if err := validate(e); err != nil {
				return "", err
			}
			if len(e.ID) != 12 || !strings.HasPrefix(e.ID, "evt_") {
				return "", errors.New("factory record: invalid approval id")
			}
			if _, err := hex.DecodeString(e.ID[4:]); err != nil {
				return "", err
			}
			if e.Commit != commit {
				return "", publish.ErrCommitChanged
			}
			actor := "@" + factory.NormalizeHandle(e.Handle)
			switch e.Actor.Kind {
			case "factory":
				actor = "factory"
			case ActorComputer:
				actor = ActorComputer
			}
			trailer := "Factory-Approval: " + e.ID + " " + actor
			if e.Commit != "" {
				trailer += " " + e.Commit
			}
			return trailer, nil
		case Started, AutoStarted, Dropped, Restored, RequestChanges, Released:
			return "", errors.New("job requires a recorded approval before publishing")
		}
	}
	return "", errors.New("job requires a recorded approval before publishing")
}

func (r *Record) path() string { return filepath.Join(r.root, "events.jsonl") }

func (r *Record) locked(ctx context.Context, exclusive bool, action func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(r.root, "events.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := filelock.Lock(f, exclusive, false); err != nil {
		return err
	}
	defer func() { _ = filelock.Unlock(f) }()
	if err := ctx.Err(); err != nil {
		return err
	}
	return action()
}

// A malformed or unfinished tail refuses new writes: silently appending would
// erase the distinction between a complete decision and an interrupted write.
func (r *Record) read(ctx context.Context) ([]Event, error) {
	data, err := os.ReadFile(r.path())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		return nil, errors.New("factory record: incomplete events.jsonl tail")
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	var events []Event
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var event Event
		err := decoder.Decode(&event)
		if err == io.EOF {
			return events, nil
		}
		if err != nil {
			return nil, fmt.Errorf("factory record: events.jsonl: %w", err)
		}
		enrich(&event)
		events = append(events, event)
	}
}
