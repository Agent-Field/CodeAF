// Package agentjob makes agent channels (AFI-ARCHITECTURE §1, "+ New
// channel"): one sentence becomes a drafted AgentJob, the person's yes makes
// a collection Topic (Origin agent) backed by a real Automation, each run of
// that Automation writes threads into the channel, and a message in the
// channel steers the job.
//
// The Automation is made through the same store, with the same admission
// law, as every other door: Trust asks_first (every run
// waits for the person's go until the ladder says otherwise), a per-run limit
// derived from the monthly budget, and run history. Nothing here loosens a
// rule: a steer that would raise the budget past the cap or let the job act
// alone is refused with ErrNeedsApproval, and trust only moves through the
// automation store's own ladder.
//
// How the two are linked: the channel's Rule.Agent.AutomationID names the
// Automation; the Automation's ID is "afi-" plus a random part and the
// channel's Key is "agent:" plus that ID, so ChannelOf finds the channel of
// any run (store.LatestByKey). The Automation's own Look.Args (watch) and
// brief (Action.Do) name the channel's key too, for the run pipeline.
package agentjob

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// Budgets, in USD a month.
const (
	DefaultBudgetUSD = 2.0
	MaxBudgetUSD     = 10.0
	// minPerRunUSD is the smallest per-run limit (a zero limit reads as the
	// automation default, so the split never rounds to it).
	minPerRunUSD = 0.000001
)

// DefaultWatchEvery is how often a watch looks when the sentence says nothing.
const DefaultWatchEvery = "1h"

// LookTool is the look of a watch agent: the brain's own signal stream for
// the job's sources. The host's automation Runner answers it.
const LookTool = "afi.signals"

// keyPrefix keys an agent channel by its Automation's ID, and
// automationPrefix starts every agent Automation's ID.
const (
	keyPrefix        = "agent:"
	automationPrefix = "afi-"
)

// Automations is the door to the automation store an agent job uses.
// *automation.Store satisfies it.
type Automations interface {
	Create(a automation.Automation) (automation.Automation, error)
	Get(id string) (automation.Automation, error)
	// UpdateIf saves a change over the revision it was read at, refusing a
	// stale one with automation.ErrOrderRevision.
	UpdateIf(a automation.Automation, revision int64) (automation.Automation, error)
	Delete(id string) error
	// Runs is the history, newest first (USD and when each ran).
	Runs(id string, limit int) ([]automation.Run, error)
}

// Deps is what an agent job needs from the host.
type Deps struct {
	Store       *store.Store
	Automations Automations
	Completer   wire.Completer
	// Connected lists the connected sources by id (ab.SourceGmail,
	// ab.SourceCalendar), the ids the draft schema enumerates.
	Connected func(ctx context.Context) []string
	Now       func() time.Time
	// Workspace is where the Automation runs: the person's home.
	Workspace string
	// Zone is the IANA zone a schedule is read in; "" is the machine's.
	Zone string
}

// Jobs drafts, creates and steers agent channels.
type Jobs struct{ d Deps }

var _ wire.AgentJobs = (*Jobs)(nil)

// New makes the agent jobs over the host's deps.
func New(d Deps) *Jobs {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Connected == nil {
		d.Connected = func(context.Context) []string { return nil }
	}
	return &Jobs{d: d}
}

// ErrNotAgent is a channel that no agent job backs.
var ErrNotAgent = errors.New("afibrain: that channel has no agent job")

// NameError is a channel name that cannot be used: not one lowercase word,
// or (Taken) already a channel's. The UI asks for another.
type NameError struct {
	Name  string
	Taken bool
	// Suggestions are free one-word names to offer instead of a taken one.
	Suggestions []string
}

// NameTaken is the typed account of a taken name (wire.NameTakenError).
func (e *NameError) NameTaken() (wire.NameTaken, bool) {
	if !e.Taken {
		return wire.NameTaken{}, false
	}
	return wire.NameTaken{Taken: e.Name, Suggestions: append([]string{}, e.Suggestions...)}, true
}

func (e *NameError) Error() string {
	if e.Taken {
		return fmt.Sprintf("afibrain: #%s already exists", e.Name)
	}
	return fmt.Sprintf("afibrain: %q is not a channel name; a name is one lowercase word", e.Name)
}

// ErrNeedsApproval is a steer that would loosen the job: a higher budget, or
// an action it would take alone. It is not applied: it waits as the pending
// change PendingID, and the caller asks the person Change. Their answer is
// Approve.
type ErrNeedsApproval struct {
	PendingID string
	Proposed  ab.AgentJob
	Why       string
	Change    string
}

// NeedsApproval is the typed account of the wait (wire.NeedsApprovalError).
func (e *ErrNeedsApproval) NeedsApproval() wire.ApprovalNeeded {
	return wire.ApprovalNeeded{PendingID: e.PendingID, Why: e.Why, Proposed: e.Proposed, Change: e.Change}
}

func (e *ErrNeedsApproval) Error() string {
	return "afibrain: that change needs your approval: " + e.Why
}

// personal refuses a scope an agent job cannot live in. The automations run
// on this computer, which never runs an organization's standing order.
func personal(scope ab.Scope) error {
	if scope != ab.ScopePersonal {
		return ab.ErrScopeWall
	}
	return nil
}

// proposal is what the model drafts or steers to, before the engine checks it.
type proposal struct {
	Name      string   `json:"name"`
	AltNames  []string `json:"altNames"`
	Job       string   `json:"job"`
	Summary   string   `json:"summary"`
	Sources   []string `json:"sources"`
	Schedule  string   `json:"schedule"`
	MayAlone  []string `json:"mayAlone"`
	BudgetUSD float64  `json:"budgetUsd"`
}

// check holds a job to the engine's rules: a known job, one summary line,
// connected sources only (the rest go to Missing), a schedule the clock
// reads, a budget within the cap (clamped) and mayAlone only where the
// sentence grants it. It never consults the model.
func (j *Jobs) check(ctx context.Context, job ab.AgentJob) (ab.AgentJob, error) {
	job.Job = strings.ToLower(strings.TrimSpace(job.Job))
	if !slices.Contains(jobs, job.Job) {
		return job, fmt.Errorf("afibrain: a job is %s, not %q", strings.Join(jobs, ", "), job.Job)
	}
	job.Summary = oneLine(job.Summary)
	if job.Summary == "" {
		return job, errors.New("afibrain: a job needs a one-line summary")
	}
	job.Sources, job.Missing = j.sources(ctx, job)
	job.Schedule = strings.TrimSpace(job.Schedule)
	if job.Schedule == "" && job.Job == ab.JobWatch {
		job.Schedule = DefaultWatchEvery
	}
	if err := j.schedule(job.Schedule).Validate(); err != nil {
		return job, fmt.Errorf("afibrain: the schedule: %w", err)
	}
	switch {
	case job.BudgetUSD <= 0 || math.IsNaN(job.BudgetUSD):
		job.BudgetUSD = DefaultBudgetUSD
	case job.BudgetUSD > MaxBudgetUSD:
		job.BudgetUSD = MaxBudgetUSD
	}
	var alone []string
	for _, a := range clean(job.MayAlone) {
		if granted(job.Sentence, a) {
			alone = append(alone, a)
		}
	}
	job.MayAlone = alone
	return job, nil
}

// schedule is the automation schedule a job's spelling makes.
func (j *Jobs) schedule(every string) automation.Schedule {
	return automation.Schedule{Every: every, Zone: j.d.Zone}
}

// name picks the first usable candidate: one lowercase word that no channel
// in scope holds. A clash is never minted around ("news2").
func (j *Jobs) name(ctx context.Context, scope ab.Scope, candidates ...string) (string, error) {
	taken, err := j.taken(ctx, scope)
	if err != nil {
		return "", err
	}
	var clash, first string
	for _, c := range candidates {
		n := ab.ChannelName(c)
		if first == "" && strings.TrimSpace(c) != "" {
			first = strings.TrimSpace(c)
		}
		if n == "" {
			continue
		}
		if u := ab.UniqueChannelName(n, taken); u != "" {
			return u, nil
		}
		if clash == "" {
			clash = n
		}
	}
	if clash != "" {
		return "", &NameError{Name: clash, Taken: true}
	}
	return "", &NameError{Name: first}
}

// suggest fills a taken-name refusal with free one-word names to offer
// instead: the taken name with a word of the summary before it ("ainews"
// for "AI news"), then "my" with it. Any other refusal passes through.
func (j *Jobs) suggest(ctx context.Context, scope ab.Scope, err error, summary string) error {
	var ne *NameError
	if !errors.As(err, &ne) || !ne.Taken {
		return err
	}
	taken, terr := j.taken(ctx, scope)
	if terr != nil {
		return err
	}
	var cands []string
	for _, w := range letterWords(summary) {
		if w == ne.Name {
			break
		}
		if len(w) <= 10 {
			cands = append(cands, w+ne.Name)
		}
	}
	if len(cands) > 2 {
		cands = cands[len(cands)-2:]
	}
	cands = append(cands, "my"+ne.Name)
	ne.Suggestions = nil
	for _, c := range cands {
		if n := ab.UniqueChannelName(c, taken); n != "" && !slices.Contains(ne.Suggestions, n) {
			ne.Suggestions = append(ne.Suggestions, n)
		}
	}
	return err
}

// taken is every channel name in scope, archived ones included (the name
// stays unique while they exist).
func (j *Jobs) taken(ctx context.Context, scope ab.Scope) ([]string, error) {
	cs, err := j.d.Store.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCollection, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Title)
	}
	return out, nil
}

// grantPhrases are how a sentence explicitly lets a job act alone.
var grantPhrases = []string{"without asking", "without checking", "don't ask", "dont ask", "no need to ask",
	"on its own", "on your own", "by yourself", "automatically", "go ahead and"}

// granted reports whether the sentence explicitly lets the job take action
// alone: it says so in words, and it says every word of the action
// ("archive" for archive, "reply" and "mail" for reply_mail).
func granted(sentence, action string) bool {
	low := strings.ToLower(sentence)
	ok := false
	for _, p := range grantPhrases {
		if strings.Contains(low, p) {
			ok = true
			break
		}
	}
	tokens := letterWords(action)
	if !ok || len(tokens) == 0 {
		return false
	}
	said := letterWords(low)
	for _, tok := range tokens {
		if len(tok) < 3 || !slices.ContainsFunc(said, func(w string) bool { return sameWord(w, tok) }) {
			return false
		}
	}
	return true
}

// sameWord reports whether w is a form of tok ("replies" of "reply",
// "archiving" of "archive"): they share all of tok but its last two letters,
// and at least four, and w adds at most a short ending.
func sameWord(w, tok string) bool {
	n := 0
	for n < len(w) && n < len(tok) && w[n] == tok[n] {
		n++
	}
	if n == len(tok) && n == len(w) {
		return true
	}
	return n >= max(4, len(tok)-2) && len(w)-n <= 4
}

// letterWords splits lowercase text into its words of letters.
func letterWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r < 'a' || r > 'z' })
}

// sources reads a job's sources against what is connected now: the
// connected ones, and the rest as missing.
func (j *Jobs) sources(ctx context.Context, job ab.AgentJob) (sources, missing []string) {
	return splitConnected(append(append([]string(nil), job.Sources...), job.Missing...), j.d.Connected(ctx))
}

// splitConnected keeps the connected sources and lists the rest as missing,
// both sides read as source ids (sourceID). Both lists are non-nil so they
// cross the wire as [] rather than null.
func splitConnected(want, connected []string) (sources, missing []string) {
	sources, missing = []string{}, []string{}
	have := map[string]bool{}
	for _, c := range sourceIDsOf(connected) {
		have[c] = true
	}
	for _, s := range sourceIDsOf(want) {
		if have[s] {
			sources = append(sources, s)
		} else {
			missing = append(missing, s)
		}
	}
	return sources, missing
}

// clean lowercases, trims and dedupes a list, keeping its order.
func clean(list []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range list {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// oneLine collapses text to one trimmed line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// newAutomationID is a fresh agent automation id.
func newAutomationID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return automationPrefix + hex.EncodeToString(b[:])
}

// KeyOf is the channel key of an agent Automation.
func KeyOf(automationID string) string { return keyPrefix + automationID }

// ChannelOf finds the agent channel an Automation backs.
func (j *Jobs) ChannelOf(ctx context.Context, scope ab.Scope, automationID string) (ab.Topic, error) {
	if strings.TrimSpace(automationID) == "" {
		return ab.Topic{}, store.ErrNotFound
	}
	t, err := j.d.Store.LatestByKey(ctx, scope, KeyOf(automationID))
	if err != nil {
		return ab.Topic{}, err
	}
	if agentOf(t) == nil {
		return ab.Topic{}, store.ErrNotFound
	}
	return t, nil
}

// agentOf is the job an agent channel holds, or nil.
func agentOf(t ab.Topic) *ab.AgentJob {
	if t.Class != ab.ClassCollection || t.Origin != ab.OriginAgent || t.Rule == nil || t.Rule.Agent == nil {
		return nil
	}
	return t.Rule.Agent
}

// channel reads an agent channel in scope (store.ErrNotFound outside it).
func (j *Jobs) channel(ctx context.Context, scope ab.Scope, id string) (ab.Topic, *ab.AgentJob, error) {
	t, err := j.d.Store.GetTopic(ctx, scope, id)
	if err != nil {
		return ab.Topic{}, nil, err
	}
	job := agentOf(t)
	if job == nil {
		return t, nil, ErrNotAgent
	}
	return t, job, nil
}
