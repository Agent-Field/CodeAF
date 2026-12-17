package main

// ── A JOB RUN BY AN AGENTFIELD REASONER, KEPT HERE AS AN ORDINARY JOB ───────
//
// A job filed with run_on (factory.Item.RunOn) is run by that reasoner on its
// node, and this file is the runner's Options.Remote: it dispatches the run,
// then keeps the job's own record of it, so the run reads exactly like a job
// this factory ran itself.
//
//   - ITS STEPS ARE THE RUN'S TOP-LEVEL CALLS. The dispatched reasoner's
//     children in AgentField's tree become Stream.Phases, named by reasoner
//     and in the order they began. Nested calls are not steps; the wire's
//     factory.agentfield_run folds them under the step that made them.
//   - A STEP THAT RAN THE CODEAF HARNESS IS AN ORDINARY CONVERSATION HERE. The
//     node relays every line of that run's own record VERBATIM; the first
//     "started" mints a conversation folder in the job's bucket, owned by the
//     job like a native step's, and every line after its header is appended to
//     its transcript.jsonl unchanged. So `agents.entries` reads that step with
//     the SAME code, into the SAME entries, as a step that ran on this machine,
//     and a held chat hears each batch through the same stage news a native
//     step's events tell (appfactory_stepstream.go).
//   - WORKAF IS THE SYSTEM OF RECORD. A batch is appended, then acked, then
//     the ack is recorded on the job (AgentFieldRun.Acked). The control plane
//     drops what was acked. Reading resumes after the recorded seq, so a
//     factory that was offline gets every line once; a batch appended but not
//     yet recorded as acked is skipped by seq on the next read, never doubled.
//   - THE JOB ENDS WITH THE RUN: done when the root succeeded, needs you with
//     the run's own words when it failed, and the person's Stop cancels the
//     whole tree.
//
// A temporary control plane outage is retried. A missing execution, a
// replaced node or bounded silence ends a lost build as a failed step.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/agentfield"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/session"
)

// afRemoteEvery is how often a running AgentField job is read.
// afStopDrain is how long a stopped run is read for after its cancel: long
// enough for the node to relay a step's last lines and the control plane to
// mark the tree, short enough that a stop never hangs on a node that is gone.
const afStopDrain = 15 * time.Second

var afRemoteEvery = 500 * time.Millisecond

const afStepOpenedPullRequest = "finished and opened "

// afClient is the part of the control plane client a remote run uses.
type afClient interface {
	Dispatch(ctx context.Context, target string, input any, owner string) (agentfield.Dispatched, error)
	Tree(ctx context.Context, run string) (agentfield.TreeNode, string, error)
	Relay(ctx context.Context, execution string, after int64) ([]agentfield.RelayEntry, error)
	RelayAck(ctx context.Context, execution string, through int64) error
	Steer(ctx context.Context, execution, message string) error
	CancelTree(ctx context.Context, run string) error
	ApprovalStatus(ctx context.Context, execution string) (agentfield.Approval, error)
	ResolveApproval(ctx context.Context, execution, decision, reason string) error
}

// afPlace is where a run's steps are written on its job: the job's own steps
// (a RunOn job, step "") or under one agentfield step of its pipeline.
type afPlace struct {
	step string
	// ask is the job's road for a harness step's question — its manager
	// first, then the person (factoryrun.Job.Ask) — nil where the run has
	// none, and life is how long such a question may wait: the step's.
	ask  func(ctx context.Context, q factory.Asked) (string, error)
	life context.Context
}

// runOf is the run record the place keeps on it, made when missing.
func (p afPlace) runOf(it *factory.Item) *factory.AgentFieldRun {
	if p.step == "" {
		if it.AgentField == nil {
			it.AgentField = &factory.AgentFieldRun{}
		}
		return it.AgentField
	}
	if it.AgentFieldSteps == nil {
		it.AgentFieldSteps = map[string]*factory.AgentFieldRun{}
	}
	if it.AgentFieldSteps[p.step] == nil {
		it.AgentFieldSteps[p.step] = &factory.AgentFieldRun{}
	}
	return it.AgentFieldSteps[p.step]
}

// recorded is the run record the place keeps, nil when none.
func (p afPlace) recorded(it factory.Item) *factory.AgentFieldRun {
	if p.step == "" {
		return it.AgentField
	}
	return it.AgentFieldSteps[p.step]
}

// afRemote runs RunOn jobs for one runner.
type afRemote struct {
	items *store.Store // the runner's jobs
	// door is the job doors of the organization's server runner, nil on any
	// other runner: a step's node that declares git_access is handed its
	// job's doors ([afRemote.withGitAccess]).
	door *factoryrun.GitDoor
	// floor is the factory a step's conversation is owned by, and whose
	// `chats/<job>` folder each step's conversation works in
	// ([factoryJobFolder]): the step runs on its node, never here.
	floor *store.Store
	// conn is the control plane now, and the node id this factory is; false
	// while the factory is not connected.
	conn func() (afClient, string, bool)
	// news tells the app a step's transcript grew.
	news func(file string)
	now  func() time.Time
	// meter is the organization's Factory model door, nil for a solo factory
	// (factory_meter_client.go).
	meter *factoryMeterClient

	mu        sync.Mutex
	files     map[string]*afMirror // by execution id
	drain     map[string]bool      // executions with nothing more to read
	cancelled map[string]bool      // run ids already cancelled on the control plane
	// asked is when each waiting execution's approval was last read, so a
	// pause is read once and then again only every afApprovalEvery.
	asked map[string]time.Time
	// subjects is each named call's subject, read once from its input
	// (afSubjectOf, or the path its reasoner declares); tried is when a read
	// that failed was last tried.
	subjects map[string]string
	tried    map[string]time.Time
	// naming is how each reasoner says its calls are named, by
	// "<node>.<reasoner>" (agentfield.Reasoner.Naming), read from the node
	// list once and again only for a reasoner it did not list, at most every
	// afSubjectRetry (namingAt).
	naming   map[string]afNaming
	namingAt time.Time
	// asking is each harness question being put to the job now, by
	// job/execution/id, with how to withdraw it.
	asking map[string]context.CancelFunc
	// answered is every harness question answered here and not yet taken
	// down by its step, by afAnsweredKey. The step reads its answer and takes
	// the question down ("ask_done") only when it reads the steer, so until
	// then its question is still among the ones it keeps asking.
	answered map[string]bool
	// opened is every ended call whose result has been read for a pull
	// request, so each is read once (pullRequestOf).
	opened map[string]bool
	// owedAt is when each answer this runner still owes the control plane
	// was last tried (owes), by execution and request, so a control plane
	// that does not answer is tried again every afApprovalEvery, not on
	// every reading.
	owedAt map[string]time.Time
}

// afApprovalEvery is how often a waiting execution's approval is read again
// while it waits: often enough that a re-plan's new body arrives within
// seconds, rarely enough that a run waiting a day asks the control plane
// little.
const afApprovalEvery = 5 * time.Second

// afDrainAfter is how long after an execution ended its relay is still read.
const afDrainAfter = time.Minute

// readToEnd reads the run, writing it on jobs, until its tree has ended and
// every harness step's record has closed ("ended" read and kept), or ctx is
// done: a step whose node died without closing is waited out to the deadline.
func (r *afRemote) readToEnd(ctx context.Context, client afClient, runID string, job int, jobs *store.Store, place afPlace) {
	for {
		if tree, _, err := client.Tree(ctx, runID); err == nil {
			if ended, _ := r.syncTo(ctx, client, jobs, job, tree, place); ended && r.recordsClosed() {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(afRemoteEvery):
		}
	}
}

// recordsClosed says every harness step this run made a conversation for has
// had its record closed.
func (r *afRemote) recordsClosed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for exec := range r.files {
		if !r.drain[exec] {
			return false
		}
	}
	return true
}

func (r *afRemote) drained(exec string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.drain[exec]
}

func (r *afRemote) markDrained(exec string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.drain == nil {
		r.drain = map[string]bool{}
	}
	r.drain[exec] = true
}

// afMirror is one harness execution's conversation on this machine.
type afMirror struct {
	file   string
	id     string
	header bool // the local header is written
	state  afRelayState
	// cpAcked is the last ack the control plane answered, in this process.
	cpAcked int64
}

func (r *afRemote) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// Run is Options.Remote.
func (r *afRemote) Run(ctx context.Context, job int) (err error) {
	it, err := r.items.Get(job)
	if err != nil {
		return err
	}
	client, node, ok := r.conn()
	if !ok {
		return errors.New(factoryrun.NoRemoteWords)
	}
	ctx, err = r.meter.open(ctx, it, "run", strings.TrimSpace(it.RunOn))
	if err != nil {
		return err
	}
	ctx = r.withGitAccess(ctx, it)
	defer func() {
		if capped := r.meter.settle(r.items, job); capped != nil && err != nil {
			err = capped
			// A run a cap stopped is over: a yes to the job's ask starts a
			// new one rather than following this one again.
			var capStop factory.SpendCapStop
			if errors.As(capped, &capStop) {
				_ = r.items.Update(job, func(it *factory.Item) error { it.AgentField = nil; return nil })
			}
		}
	}()
	run := it.AgentField
	if run == nil || run.ExecutionID == "" {
		if it.ModelQuote != nil {
			return provider.ErrQuoteUnsupported
		}
		input := map[string]any{"job": it.ID, "title": it.Title, "body": it.Body, "event": afJobEvent(it)}
		afHandAccess(ctx, client, strings.TrimSpace(it.RunOn), input)
		fresh, err := r.dispatch(ctx, client, node, strings.TrimSpace(it.RunOn), input)
		if err != nil {
			return err
		}
		if err := r.items.Update(job, func(it *factory.Item) error { it.AgentField = fresh; return nil }); err != nil {
			return err
		}
		run = fresh
	}
	return r.follow(ctx, client, job, run.RunID, afPlace{})
}

// Step is the Executor of an agentfield step (factory.StageAgentField): it
// starts the step's reasoner on the control plane with the input the step
// maps from the job, follows the run with its executions folded under the
// step, and ends when the run does — done when it succeeded, the run's own
// words when it failed. A run this step already started and that has not
// ended (a restart, a lease taken again) is followed, never started twice.
//
// In an organization the step first opens the job's model access at the
// organization's model door, so what the node spends is the job's and is held
// to its budget, and after the run books what the node spent into the job and
// ends the access. A run the door stopped at a limit ends with that limit's
// own sentence.
func (r *afRemote) Step(ctx context.Context, job factoryrun.Job) (factory.StageResult, error) {
	if r.meter == nil {
		return r.step(ctx, job)
	}
	target, _ := factory.AgentFieldTargetWord(firstNonEmpty(job.Stage.Target, job.Stage.Ask))
	it, err := r.items.Get(job.Item.ID)
	if err != nil {
		return factory.StageResult{}, err
	}
	ctx, err = r.meter.open(ctx, it, job.Stage.Name, target)
	if err != nil {
		return factory.StageResult{}, err
	}
	ctx = r.withGitAccess(ctx, it)
	res, err := r.step(ctx, job)
	if capped := r.meter.settle(r.items, it.ID); capped != nil && err != nil {
		err = capped
	}
	return res, err
}

func (r *afRemote) step(ctx context.Context, job factoryrun.Job) (factory.StageResult, error) {
	st := job.Stage
	target, err := factory.AgentFieldTargetWord(firstNonEmpty(st.Target, st.Ask))
	if err != nil {
		return factory.StageResult{}, errors.New("this agentfield step names no reasoner: " + err.Error())
	}
	client, node, ok := r.conn()
	if !ok {
		return factory.StageResult{}, errors.New(factoryrun.NoRemoteWords)
	}
	it, err := r.items.Get(job.Item.ID)
	if err != nil {
		return factory.StageResult{}, err
	}
	place := afPlace{step: st.Name, ask: job.Ask, life: ctx}
	defer r.dropAsks(it.ID)
	run := place.recorded(it)
	// A RUN THAT ENDED WHILE NOTHING HERE WAS LEFT TO SAY SO IS READ, NEVER
	// STARTED AGAIN. A quit that lands seconds after the run finished (or a
	// lease let go then) leaves the step running with the run's end already
	// on its record and still owed to the step ([factory.AgentFieldRun]'s
	// EndOwed); the round a runner takes up next reads that end as its
	// outcome — its pull request, its words — and never begins a second run,
	// in Manual or Auto alike. A round begun afresh after the step read its
	// run's end (Run again, Try again, Reopen) starts a run of its own.
	if run == nil || run.ExecutionID == "" || (!run.Ended.IsZero() && !afRoundsRun(job, *run)) {
		if err := factory.AgentFieldInputReady(it, st); err != nil {
			return factory.StageResult{}, err
		}
		if it.ModelQuote != nil {
			return factory.StageResult{}, provider.ErrQuoteUnsupported
		}
		fresh, err := r.dispatch(ctx, client, node, target, afTypedInput(ctx, client, target, factory.AgentFieldInput(it, st)))
		if err != nil {
			return factory.StageResult{}, err
		}
		fresh.EndOwed = true
		fresh.PullRequestBefore = it.PullRequest != nil
		if err := r.items.Update(it.ID, func(it *factory.Item) error {
			*place.runOf(it) = *fresh
			return nil
		}); err != nil {
			return factory.StageResult{}, err
		}
		run = fresh
		if job.Log != nil {
			job.Log("started its run on AgentField")
		}
	}
	// THE STEP TAKES ITS RUN'S END ONCE: from here on, every way this call
	// returns having read how the run ended clears EndOwed, so a later round
	// is a new start. A return cut short (an engine closing, a lease let go)
	// leaves the end owed for the runner that takes the job next.
	read := false
	defer func() {
		if read {
			_ = r.items.Update(it.ID, func(it *factory.Item) error {
				if run := place.recorded(*it); run != nil {
					run.EndOwed = false
				}
				return nil
			})
			if r.floor != nil && r.floor != r.items {
				_ = r.floor.Update(it.ID, func(it *factory.Item) error {
					if run := place.recorded(*it); run != nil {
						run.EndOwed = false
					}
					return nil
				})
			}
		}
	}()
	if err := r.follow(ctx, client, it.ID, run.RunID, place); err != nil {
		// A RUN THAT ENDED BADLY READS AS THE STEP, never as the reasoner's
		// id: "Build on AgentField failed: …".
		var ended afRunEnded
		if ctx.Err() == nil && errors.As(err, &ended) {
			read = true
			return factory.StageResult{}, errors.New(ended.step(st))
		}
		return factory.StageResult{}, err
	}
	if ctx.Err() != nil {
		return factory.StageResult{}, ctx.Err()
	}
	read = true
	// THE STEP'S OUTPUT IS WHAT IT DID, in words: the step's own label
	// already heads every line a person reads it on ("Build on AgentField ·
	// done · finished and opened …"), so the reasoner's id never repeats it.
	out := "finished"
	opened := false
	// A PULL REQUEST THE RUN OPENED IS THE JOB'S, WHATEVER THE RUN SAYS
	// AFTER: its link is read off the run's result, wherever the reasoner put
	// it, and kept before the result's own word on success is weighed, so a
	// run that opened a pull request and then reported failure leaves the
	// pull request on the job beside the failure.
	if results, ok := client.(interface {
		Result(context.Context, string) (json.RawMessage, error)
	}); ok {
		if raw, err := results.Result(ctx, run.ExecutionID); err == nil {
			if link, _ := factory.PullRequestIn(raw); link != "" {
				openedBefore := run.PullRequestBefore || afStepHadPullRequest(it, st)
				if len(it.Stages) == 1 || !openedBefore {
					out = afStepOpenedPullRequest + link
				}
				opened = true
				afKeepPullRequest(r.items, it.ID, raw)
			}
			// A RUN THAT ENDED CLEANLY AND SAYS IT DID NOT SUCCEED IS NOT
			// DONE: a reasoner may end a rejected plan, or work that failed
			// its own checks, as a clean run whose result is
			// {success:false, summary:"…"}, and the job then ends with those
			// words rather than as work finished.
			var said struct {
				Success *bool  `json:"success"`
				Summary string `json:"summary"`
			}
			if json.Unmarshal(raw, &said) == nil && said.Success != nil && !*said.Success {
				// THE FAILURE SAYS THE OUTCOME, THE STEP KEEPS THE REPORT. The
				// failure's detail and headline are the run's own last word
				// about how it ended — its newest note on the control plane
				// ("No pull request: the build did not pass verification"),
				// in plain words — and the reasoner's whole summary, which is
				// its raw report with any command output, is the step's
				// output, folded under it.
				// A run that left no note says how it ended in its summary
				// ("Plan rejected: not now"); the outcome is read from the
				// words' shape alone ([factory.AgentFieldOutcome]).
				notes := afNoteWords(ctx, client, run.ExecutionID)
				if !opened && factory.AgentFieldNoChange(append(notes, said.Summary)...) {
					return afNothingToChange(said.Summary)
				}
				outcome := factory.AgentFieldOutcome(factory.AgentFieldTellingNote(notes), said.Summary, notes...)
				words := factory.AgentFieldDidNotSucceed(st, outcome)
				res := factory.StageResult{Output: strings.TrimSpace(said.Summary), Summary: firstNonEmpty(outcome, words)}
				return res, errors.New(words)
			}
			// A RUN THAT CHANGED NOTHING HAS SHIPPED NOTHING. It may end
			// cleanly — the work it was asked for was already there — and its
			// own notes say the change came out empty ("No commits between
			// main and …"): the job then ends with that said in plain words,
			// where the person finds it, never as shipped with no pull
			// request and no reason.
			if !opened {
				var summary struct {
					Summary string `json:"summary"`
				}
				_ = json.Unmarshal(raw, &summary)
				if factory.AgentFieldNoChange(append(afNoteWords(ctx, client, run.ExecutionID), summary.Summary)...) {
					return afNothingToChange(summary.Summary)
				}
			}
		}
	}
	return factory.StageResult{Done: true, Output: out}, nil
}

// afStepHadPullRequest recovers attribution for older run records that lack
// PullRequestBefore. A PR binding required the link before dispatch; an earlier
// opening receipt also proves another step supplied it before this run.
func afStepHadPullRequest(it factory.Item, st factory.Stage) bool {
	if it.PullRequest == nil {
		return false
	}
	for _, value := range st.Input {
		if strings.Contains(value, "{pr_url}") {
			return true
		}
	}
	if it.Stream == nil {
		return false
	}
	for _, ph := range it.Stream.Phases {
		if ph.Name == st.Name {
			break
		}
		if ph.Result != nil && ph.Result.Output == afStepOpenedPullRequest+it.PullRequest.URL {
			return true
		}
	}
	return false
}

// afNothingToChange is the end of an agentfield step whose run made no
// change: the step is done — nothing failed, nothing is the person's to fix —
// and its output is [factory.AgentFieldNothingToChange], which the job's read
// carries as its state's detail (api.PresentJob) so the person is told why
// there is no pull request. The run's own summary stays in its notes.
func afNothingToChange(summary string) (factory.StageResult, error) {
	res := factory.StageResult{Done: true, Output: factory.AgentFieldNothingToChange}
	if summary = strings.TrimSpace(summary); summary != "" {
		res.Notes = []string{summary}
	}
	return res, nil
}

// afRoundsRun says run, which has ended, is the run of the round job is, so
// its end is read rather than a second run started:
//
//   - a run whose end its step has not read yet ([factory.AgentFieldRun]'s
//     EndOwed) is the step's, whichever round takes it up and whatever its
//     start time says — unless someone stopped it, since a stopped run is never
//     a later round's outcome (Reopen after a Reject starts afresh);
//   - a record written before EndOwed was kept is the round's when that round
//     is the one a restart cut short and picked up (job.Continuing) and the
//     step began no later than the run did, as before.
//
// Any other round of the step is a fresh start and runs again.
func afRoundsRun(job factoryrun.Job, run factory.AgentFieldRun) bool {
	if run.EndOwed {
		return job.Continuing || !factory.AgentFieldRunStopped(run)
	}
	if !job.Continuing || run.Began.IsZero() {
		return false
	}
	if s := job.Item.Stream; s != nil {
		for _, ph := range s.Phases {
			if ph.Name == job.Stage.Name {
				return ph.Started.IsZero() || !run.Began.Before(ph.Started)
			}
		}
	}
	return true
}

// CarryStop is the worker's [factoryworker.Options.CarryStop]: it carries a
// person's Stop that landed while no runner held the job to every run of the
// job that has not ended. THE PERSON'S STOP STOPS THE WHOLE RUN WHEREVER IT
// LANDED: each live run is cancelled on the control plane and read to its end
// onto the factory's own job, exactly as [afRemote.follow] does for a Stop
// that reached a runner following the run. A control plane it cannot reach is
// an error, and the job is offered again once this hold runs out.
func (r *afRemote) claimCancelTree(runID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancelled[runID] {
		return false
	}
	if r.cancelled == nil {
		r.cancelled = map[string]bool{}
	}
	r.cancelled[runID] = true
	return true
}

func (r *afRemote) releaseCancelTree(runID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cancelled, runID)
}

func (r *afRemote) cancelTreeOnce(ctx context.Context, client afClient, runID string) error {
	if !r.claimCancelTree(runID) {
		return nil
	}
	if err := client.CancelTree(ctx, runID); err != nil {
		r.releaseCancelTree(runID)
		return err
	}
	return nil
}

func (r *afRemote) CarryStop(ctx context.Context, it factory.Item) error {
	client, _, ok := r.conn()
	if !ok {
		return errors.New(factoryrun.NoRemoteWords)
	}
	jobs := r.items
	if r.floor != nil {
		jobs = r.floor
		if fresh, err := r.floor.Get(it.ID); err == nil {
			it = fresh
		}
	}
	type live struct {
		run   string
		place afPlace
	}
	var runs []live
	if run := it.AgentField; run != nil && run.ExecutionID != "" && run.Ended.IsZero() && run.RunID != "" {
		runs = append(runs, live{run.RunID, afPlace{}})
	}
	names := make([]string, 0, len(it.AgentFieldSteps))
	for name := range it.AgentFieldSteps {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if run := it.AgentFieldSteps[name]; run != nil && run.ExecutionID != "" && run.Ended.IsZero() && run.RunID != "" {
			runs = append(runs, live{run.RunID, afPlace{step: name}})
		}
	}
	for _, l := range runs {
		cancelCtx, cancel := context.WithTimeout(ctx, afStopDrain)
		err := r.cancelTreeOnce(cancelCtx, client, l.run)
		if err == nil {
			r.readToEnd(cancelCtx, client, l.run, it.ID, jobs, l.place)
		}
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

// afKeepPullRequest attaches the pull request raw names to the job, unless
// the job already holds one: the first a run reports is the job's.
func afKeepPullRequest(jobs *store.Store, job int, raw json.RawMessage) bool {
	link, n := factory.PullRequestIn(raw)
	if link == "" {
		return false
	}
	_ = jobs.Update(job, func(it *factory.Item) error {
		if it.PullRequest == nil {
			it.PullRequest = &factory.PullRequest{URL: link, Number: n, State: factory.PROpen}
			it.Publish = "pr"
		}
		return nil
	})
	return true
}

// pullRequestOf reads, once each, the result of every call in steps that has
// ended, well or not, and attaches the first pull request one names to the job. THE
// JOB PAGE FOLLOWS THE RUN: a call that opened a pull request may end long
// before the run does, and the page says "to come" until it is attached.
func (r *afRemote) pullRequestOf(ctx context.Context, client afClient, jobs *store.Store, job int, steps []afStep) {
	results, ok := client.(interface {
		Result(context.Context, string) (json.RawMessage, error)
	})
	if !ok {
		return
	}
	unread := func(exec string) bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return !r.opened[exec]
	}
	read := func(exec string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.opened == nil {
			r.opened = map[string]bool{}
		}
		r.opened[exec] = true
	}
	for _, step := range steps {
		exec := step.node.ExecutionID
		// EVERY CALL THAT ENDED IS READ, HOWEVER IT ENDED: one that opened a
		// pull request and then failed its own checks still reports it.
		if exec == "" || !afEnded(step.node.Status) || !unread(exec) {
			continue
		}
		raw, err := results.Result(ctx, exec)
		if err != nil {
			continue
		}
		read(exec)
		if afKeepPullRequest(jobs, job, raw) {
			return
		}
	}
}

// dispatch starts target on the control plane and answers the run's record.
func (r *afRemote) dispatch(ctx context.Context, client afClient, node, target string, input any) (*factory.AgentFieldRun, error) {
	d, err := client.Dispatch(ctx, target, input, node)
	if err != nil {
		return nil, err
	}
	fresh := &factory.AgentFieldRun{Target: target, ExecutionID: d.ExecutionID, RunID: firstNonEmpty(d.RunID, d.WorkflowID, d.ExecutionID), Began: r.clock(), Status: d.Status}
	// The run's page, for the job's source link, when the client knows
	// the control plane's address.
	if pages, ok := client.(interface{ RunURL(string) string }); ok {
		fresh.URL = pages.RunURL(fresh.RunID)
	}
	// The node's machine, for the job's "runs on" fact.
	if nodes, ok := client.(interface {
		NodeHost(context.Context, string) string
	}); ok {
		n, _, _ := strings.Cut(fresh.Target, ".")
		fresh.Host = nodes.NodeHost(ctx, n)
	}
	if nodes, ok := client.(interface {
		NodeInstance(context.Context, string) string
	}); ok {
		n, _, _ := strings.Cut(fresh.Target, ".")
		fresh.NodeInstance = nodes.NodeInstance(ctx, n)
	}
	fresh.ProgressAt = r.clock()
	return fresh, nil
}

// follow reads the run onto its place until it ends, and answers how it
// ended: nil when it succeeded, the run's words when it did not. Its ctx
// ending is the person's Stop: the whole run is cancelled, and still read to
// its end.
func (r *afRemote) follow(ctx context.Context, client afClient, job int, runID string, place afPlace) error {
	tick := time.NewTicker(afRemoteEvery)
	defer tick.Stop()
	var checked time.Time
	for {
		tree, _, err := client.Tree(ctx, runID)
		lost := false
		if checked.IsZero() || r.clock().Sub(checked) >= afApprovalEvery {
			checked = r.clock()
			// Pull the newest relay before checking the inactivity clock.
			if err == nil && !afEnded(tree.Status) {
				_, _ = r.syncTo(ctx, client, r.items, job, tree, place)
			}
			// A person's Stop is the Stop path's to end, never a loss.
			if it, readErr := r.items.Get(job); readErr == nil && !factory.StoppedByPerson(it) {
				if run := place.recorded(it); run != nil {
					if words := r.lostRun(ctx, client, *run, tree, err); words != "" {
						tree = afLostTree(*run, tree, words)
						err, lost = nil, true
					}
				}
			}
		}
		if err == nil {
			ended, failure := r.syncTo(ctx, client, r.items, job, tree, place)
			if ended {
				if lost {
					r.cancelLostTree(ctx, client, runID)
					return failure
				}
				// A RUN THAT ENDED IS STILL READ TO ITS LAST LINE: a node
				// relays a step's record beside the step, so its last lines
				// (and its "ended") can reach the control plane after the run
				// is over, and the control plane holds them until this
				// factory acks them.
				// THE DRAIN NEVER HOLDS A QUIT. It is bounded by the reading's
				// own life as well as afStopDrain: an engine closing or a lease
				// let go ends it at once, the run's end is already on the job
				// (written above), and the round a restart picks up reads it
				// again (afRoundsRun). A drain that ran on past a quit held the
				// local factory's shutdown for its whole wait.
				drainCtx, cancel := context.WithTimeout(ctx, afStopDrain)
				r.readToEnd(drainCtx, client, runID, job, r.items, place)
				cancel()
				return failure
			}
		}
		select {
		case <-ctx.Done():
			// ONLY THE PERSON'S STOP CANCELS THE RUN. Anything else that ends
			// this reading — the engine closing, the lease let go, a desk
			// quitting — lets go of a run that does not run here: the
			// control plane's run goes on, and the next start follows it
			// again (factoryrun.StoppedHere).
			if !factoryrun.StoppedHere(ctx) {
				return ctx.Err()
			}
			// THE PERSON'S STOP STOPS THE WHOLE RUN, not only this reading.
			cancelCtx, cancel := context.WithTimeout(context.Background(), afStopDrain)
			_ = r.cancelTreeOnce(cancelCtx, client, runID)
			// AND THE RUN IS STILL READ TO ITS END. A step's last lines reach
			// the control plane after the stop, and the control plane holds
			// them until this factory acks them: a reader that went home at
			// the stop would leave them there for good, and the job would go
			// on saying its run is running. A worker lets its copy of a
			// stopped job go within seconds and the factory takes no more
			// reports for it, so the end is written on the factory's own job.
			jobs := r.items
			if r.floor != nil {
				jobs = r.floor
			}
			r.readToEnd(cancelCtx, client, runID, job, jobs, place)
			cancel()
			return ctx.Err()
		case <-tick.C:
		}
		if c, _, ok := r.conn(); ok {
			client = c
		}
	}
}

// afJobEvent is the event that filed the job, as the trigger handed it over,
// or nothing.
func afJobEvent(it factory.Item) any {
	if strings.TrimSpace(it.SourceRef) == "" {
		return nil
	}
	return map[string]string{"source": string(it.Origin), "ref": it.SourceRef}
}

// sync writes one reading of the tree onto the job: its steps, and every
// harness step's new lines. It says whether the run has ended, and how.
func (r *afRemote) sync(ctx context.Context, client afClient, job int, root agentfield.TreeNode) (bool, error) {
	return r.syncTo(ctx, client, r.items, job, root, afPlace{})
}

// syncTo is sync writing the job in jobs: the runner's own store while the
// run is followed, the factory's once a stop has let the runner's copy go.
func (r *afRemote) syncTo(ctx context.Context, client afClient, jobs *store.Store, job int, root agentfield.TreeNode, place afPlace) (bool, error) {
	it, err := jobs.Get(job)
	if err != nil {
		return false, nil
	}
	var reserved []string
	if place.step != "" {
		reserved = afReserved(it, place.step)
	}
	steps := afFlattenNamed(root, r.namesFor(ctx, client, root), reserved...)
	wait := r.waitOf(ctx, client, root, steps, place.recorded(it), place)
	if wait != nil && r.owes(ctx, client, jobs, job, place.recorded(it), *wait) {
		// THE PERSON ALREADY ANSWERED THIS PAUSE and the control plane has
		// it now: nothing to ask.
		wait = nil
	}
	chats := map[string]string{}
	for _, step := range steps {
		if m := r.pull(ctx, client, it, step, place); m != nil {
			chats[step.node.ExecutionID] = m.file
		}
	}
	if it.PullRequest == nil {
		r.pullRequestOf(ctx, client, jobs, job, steps)
	}
	now := r.clock()
	ended := afEnded(root.Status)
	key := r.progressKey(root)
	_ = jobs.Update(job, func(it *factory.Item) (err error) {
		// A READING THAT CHANGES NOTHING WRITES NOTHING. A run waiting on a
		// person is read every afRemoteEvery for as long as it waits, and a
		// write is a new revision, Changed stamped now and every watcher of
		// the factory's folder woken: the ninth live round's idle engine
		// rewrote such a job twice a second to say the same thing.
		seen, _ := json.Marshal(it)
		if it.Stream == nil {
			it.Stream = &factory.Stream{Started: now}
		}
		defer func() {
			if after, _ := json.Marshal(it); seen != nil && bytes.Equal(seen, after) {
				err = errAFReadingUnchanged
			}
		}()
		run := place.runOf(it)
		run.Status = root.Status
		if run.ProgressKey != key {
			if run.ProgressKey != "" || run.ProgressAt.IsZero() {
				run.ProgressAt = now
			}
			run.ProgressKey = key
		}
		stages := make([]factory.Stage, 0, len(steps))
		phases := make([]factory.Phase, 0, len(steps))
		cur := -1
		for i, step := range steps {
			n := step.node
			// A STEP IS A CHAT ONLY WHEN IT HAS A CONVERSATION: an execution
			// that runs the codeaf harness relays its record and gets one, and
			// every other execution is the reasoner's plain code — drawn as a
			// native command step ("check"), with no chat and no steer box. A
			// reasoner that does some code before it calls the harness reads
			// as a check until the harness's first line arrives.
			kind := factory.StageCheck
			if chats[n.ExecutionID] != "" {
				kind = factory.StageChat
			}
			stages = append(stages, factory.Stage{Name: step.name, Label: step.label, Parent: step.parent, Group: step.group, GroupLabel: step.groupLabel, Kind: kind, On: true})
			p := factory.Phase{Name: step.name, Kind: kind, State: afPhaseState(n.Status), Chat: chats[n.ExecutionID]}
			p.Started = afTime(n.StartedAt)
			if n.CompletedAt != nil {
				p.At = afTime(*n.CompletedAt)
			}
			if p.State == factory.PhaseSkipped {
				p.SkipReason = "cancelled"
			}
			if p.State == factory.PhaseFailed && n.StatusReason != nil {
				p.Note = *n.StatusReason
			}
			if p.State == factory.PhaseRunning && step.parent == "" && cur < 0 {
				cur = i
			}
			phases = append(phases, p)
		}
		if cur < 0 {
			cur = len(phases) - 1
		}
		if place.step == "" {
			it.Stages = stages
			it.Stream.Phases, it.Stream.Cur = phases, max(cur, 0)
		} else {
			run.Stages, run.Phases = stages, phases
		}
		run.Waiting = wait
		if ended {
			run.Waiting = nil
		}
		if w := run.Waiting; w != nil {
			// EACH DISTINCT PAUSE IS ONE ROUND: the same approval read again is
			// not a new one, a re-plan after "Ask for changes" is.
			n := len(run.Asks)
			if n == 0 || run.Asks[n-1].Execution != w.Execution || run.Asks[n-1].RequestID != w.RequestID || run.Asks[n-1].Body != w.Body {
				run.Asks = append(run.Asks, factory.AgentFieldAsk{RequestID: w.RequestID, Execution: w.Execution, Body: w.Body, At: w.At})
				if over := len(run.Asks) - factory.AgentFieldAsksMost; over > 0 {
					run.Asks = append([]factory.AgentFieldAsk(nil), run.Asks[over:]...)
				}
			}
		}
		factoryrun.SyncAgentFieldWait(it, now)
		if ended {
			run.Ended = now
			if root.StatusReason != nil {
				run.Error = *root.StatusReason
			}
		}
		return nil
	})
	if !ended {
		return false, nil
	}
	if afSucceeded(root.Status) {
		return true, nil
	}
	end := afRunEnded{status: strings.ToLower(root.Status)}
	if root.StatusReason != nil {
		end.reason = strings.TrimSpace(*root.StatusReason)
	}
	return true, end
}

// errAFReadingUnchanged ends a reading's job write that would have written the
// job as it already is; nothing is written.
var errAFReadingUnchanged = errors.New("the run's reading changed nothing")

// afRunEnded is a run that ended without succeeding: the control plane's
// status and its reason. Its Error is the whole-job run's sentence; an
// agentfield step reads it as the step instead ([afRunEnded.step]).
type afRunEnded struct{ status, reason string }

func (e afRunEnded) Error() string {
	words := "the AgentField run " + e.status
	if e.reason != "" {
		words += ": " + e.reason
	}
	return words
}

// step is the ended run as its step's failure, in the step's words and the
// control plane's reason in plain ones.
func (e afRunEnded) step(st factory.Stage) string {
	if strings.HasPrefix(e.reason, "The SWE-AF build ") || strings.HasPrefix(e.reason, "The AgentField run ") {
		return e.reason
	}
	verb := e.status
	switch e.status {
	case "cancelled", "canceled":
		verb = "was cancelled"
	case "timeout", "timed_out":
		verb = "timed out"
	case "":
		verb = "ended"
	}
	words := factory.AgentFieldStepWords(st) + " " + verb
	if why := factory.AgentFieldOutcomeWords(e.reason); why != "" {
		words += ": " + why
	}
	return words
}

// afOutcomeNote is the note the run's own execution left on the control
// plane that says how it ended, "" when it left none or the control plane
// cannot say. A NOTE IS CHOSEN BY WHAT IT SAYS, NEVER BY WHEN ALONE: a
// reasoner may write a tidy-up note after the one that decided the run ("Repo
// finalized: …" 8 ms after "No pull request: the build did not pass …"), so
// the note that says no pull request was opened, or that something failed,
// wins over a newer one that only reports progress
// ([factory.AgentFieldTellingNote]). No tag or pipeline name is read.
func afOutcomeNote(ctx context.Context, client afClient, execution string) string {
	return factory.AgentFieldTellingNote(afNoteWords(ctx, client, execution))
}

// afNoteWords is every note the run's execution left, oldest first, nil when
// it left none or the control plane cannot say.
func afNoteWords(ctx context.Context, client afClient, execution string) []string {
	notes, ok := client.(interface {
		Notes(context.Context, string) ([]agentfield.Note, error)
	})
	if !ok || strings.TrimSpace(execution) == "" {
		return nil
	}
	all, err := notes.Notes(ctx, execution)
	if err != nil {
		return nil
	}
	all = slices.Clone(all)
	slices.SortStableFunc(all, func(a, b agentfield.Note) int { return a.Timestamp.Compare(b.Timestamp) })
	words := make([]string, 0, len(all))
	for _, n := range all {
		if strings.TrimSpace(n.Message) != "" {
			words = append(words, n.Message)
		}
	}
	return words
}

// afStep is one execution of the run as a step of the job.
type afStep struct {
	node   agentfield.TreeNode
	name   string // unique in the job
	label  string // the reasoner in a person's words: "Investigate ncruces"
	parent string // the calling step's name; "" at the top
	group  string // shared by siblings that ran at the same time
	// groupLabel is what a group of steps that ran at once is called: the
	// words its members' labels share ("Investigate"), "" when they share none.
	groupLabel string
	// base is the reasoner's own label, before the call's subject: what a
	// group's members share.
	base string
}

// afFlatten is every execution under root, each after the step that called
// it, siblings in the order they began. A STEP'S NAME IS ITS IDENTITY AND IS
// ONE WORD (factory.StageWord: 2 to 12 letters and digits), so it is the
// reasoner's letters — search_docs is searchdocs — numbered when the reasoner
// is called more than once in the run (investigate1, investigate2, …). ITS
// LABEL IS THE REASONER IN A PERSON'S WORDS (afLabel): every place a person
// reads the step — the rail, the chat, the activity — reads the label, so
// it is never a code name like investigate_ncruces.
func afFlatten(root agentfield.TreeNode, reserved ...string) []afStep {
	return afFlattenNamed(root, afNames{}, reserved...)
}

// afFlattenNamed is afFlatten with each call's subject (by execution, from
// its input: afSubjectOf) in its label, so calls of one reasoner that fan
// out read apart — "Investigate goccy/go-json", "Coder · add Len() to
// Ledger" — while the group they make is still named by the reasoner's words.
func afFlattenNamed(root agentfield.TreeNode, names afNames, reserved ...string) []afStep {
	count := map[string]int{}
	var tally func(n agentfield.TreeNode)
	tally = func(n agentfield.TreeNode) {
		for _, c := range n.Children {
			count[afReasoner(c)]++
			tally(c)
		}
	}
	tally(root)
	seen := map[string]int{}
	// A RUN UNDER A PIPELINE STEP NEVER TAKES ONE OF THE PIPELINE'S NAMES:
	// a step is found by its name, so a run's `plan` beside the job's own
	// would be two steps answering to one word.
	taken := map[string]bool{}
	for _, name := range reserved {
		taken[name] = true
	}
	var out []afStep
	var walk func(n agentfield.TreeNode, parent string)
	walk = func(n agentfield.TreeNode, parent string) {
		kids := append([]agentfield.TreeNode(nil), n.Children...)
		// A call that has not begun has no start yet and goes last.
		sort.SliceStable(kids, func(i, j int) bool {
			a, b := afTime(kids[i].StartedAt), afTime(kids[j].StartedAt)
			if a.IsZero() || b.IsZero() {
				return !a.IsZero() && b.IsZero()
			}
			return a.Before(b)
		})
		named := make([]afStep, len(kids))
		for i, c := range kids {
			reasoner := afReasoner(c)
			n := 0
			if count[reasoner] > 1 {
				seen[reasoner]++
				n = seen[reasoner]
			}
			base := names.labels[c.ExecutionID]
			if base == "" {
				base = afLabel(reasoner)
			}
			step := afStep{node: c, name: afStepWord(reasoner, n, taken), parent: parent, label: afSubjectLabel(base, names.subjects[c.ExecutionID]), base: base}
			named[i] = step
		}
		afGroup(named)
		for _, step := range named {
			out = append(out, step)
			walk(step.node, step.name)
		}
	}
	walk(root, "")
	return out
}

// afStepWord is reasoner as one step word, numbered n when n > 0, and not
// one already taken in the job.
func afStepWord(reasoner string, n int, taken map[string]bool) string {
	base := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, reasoner)
	if utf8.RuneCountInString(base) < 2 {
		base = "step" + base
	}
	for try := n; ; try++ {
		suffix := ""
		if try > 0 {
			suffix = strconv.Itoa(try)
		}
		word := []rune(base)
		if len(word)+len(suffix) > 12 {
			word = word[:12-len(suffix)]
		}
		name := string(word) + suffix
		if !taken[name] {
			taken[name] = true
			return name
		}
		if try == 0 {
			try = 1
		}
	}
}

func afReasoner(n agentfield.TreeNode) string {
	if name := strings.TrimSpace(n.ReasonerID); name != "" {
		return name
	}
	return "step"
}

// afGroup gives siblings whose times overlap one group, named by the first of
// them. Steps are in the order they began; one still running has no end yet.
func afGroup(steps []afStep) {
	for i := 0; i < len(steps); {
		end := afEnd(steps[i].node)
		j := i + 1
		for j < len(steps) && !afTime(steps[j].node.StartedAt).IsZero() && (end.IsZero() || afTime(steps[j].node.StartedAt).Before(end)) {
			if e := afEnd(steps[j].node); e.IsZero() || (!end.IsZero() && e.After(end)) {
				end = e
			}
			j++
		}
		if j-i > 1 {
			labels := make([]string, 0, j-i)
			for k := i; k < j; k++ {
				labels = append(labels, firstNonEmpty(steps[k].base, steps[k].label))
			}
			shared := afSharedWords(labels)
			for k := i; k < j; k++ {
				steps[k].group, steps[k].groupLabel = steps[i].name, shared
			}
		}
		i = j
	}
}

// afLabel is a reasoner's name as a person reads it: its words split on
// underscores, dashes, dots and case changes, the first capitalised and the
// rest as written — investigate_ncruces is "Investigate ncruces",
// draftReply is "Draft reply". A name with no letters is left as it is.
func afLabel(reasoner string) string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = cur[:0]
		}
	}
	prev := rune(0)
	for _, r := range strings.TrimSpace(reasoner) {
		switch {
		case r == '_' || r == '-' || r == '.' || unicode.IsSpace(r):
			flush()
		case unicode.IsUpper(r) && unicode.IsLower(prev):
			flush()
			cur = append(cur, unicode.ToLower(r))
		default:
			cur = append(cur, r)
		}
		prev = r
	}
	flush()
	if len(words) == 0 {
		return strings.TrimSpace(reasoner)
	}
	// EVERY WORD IS KEPT. A reasoner that wants another label declares it
	// (agentfield.Reasoner.Naming); the factory guesses at no pipeline's
	// naming habits, so run_coder reads "Run coder".
	first := []rune(words[0])
	first[0] = unicode.ToUpper(first[0])
	words[0] = string(first)
	return strings.Join(words, " ")
}

// afSharedWords is the leading words every label shares: "Investigate" for
// "Investigate ncruces", "Investigate mattn" and "Investigate modernc"; the
// whole label when they are all the same; "" when the first words differ.
func afSharedWords(labels []string) string {
	if len(labels) == 0 {
		return ""
	}
	shared := strings.Fields(labels[0])
	for _, l := range labels[1:] {
		w := strings.Fields(l)
		n := 0
		for n < len(shared) && n < len(w) && w[n] == shared[n] {
			n++
		}
		shared = shared[:n]
	}
	return strings.Join(shared, " ")
}

// afEnd is when n ended, zero while it runs.
func afEnd(n agentfield.TreeNode) time.Time {
	if n.CompletedAt == nil {
		return time.Time{}
	}
	return afTime(*n.CompletedAt)
}

// pull keeps one step's conversation: every relayed line after the last one
// kept is appended, then the record says so, then the control plane is told.
// It answers the step's conversation, nil while it has none.
func (r *afRemote) pull(ctx context.Context, client afClient, it factory.Item, step afStep, place afPlace) *afMirror {
	exec, name := step.node.ExecutionID, step.name
	m := r.mirror(it, exec, name, false)
	// AN ACK THAT FAILED IS SENT AGAIN: the lines are kept, so the next read
	// answers nothing, and without this the pipe would hold them until its
	// retention ceiling.
	if m != nil && m.state.Acked > m.cpAcked {
		if client.RelayAck(ctx, exec, m.state.Acked) == nil {
			m.cpAcked = m.state.Acked
		}
	}
	// AN ANSWER IS KEPT ON DISK WITH THE QUESTIONS, at the next reading
	// whether or not the step relayed anything since: a factory that
	// restarts before the step takes its question down does not ask it again.
	if m != nil && len(m.state.Asks) > 0 {
		if kept := r.unanswered(it.ID, exec, m.state.Asks); len(kept) != len(m.state.Asks) {
			m.state.Asks = kept
			_ = m.save()
		}
	}
	if r.drained(exec) {
		return m
	}
	var after int64
	if m != nil {
		after = m.state.Acked
	}
	entries, err := client.Relay(ctx, exec, after)
	if err != nil {
		return m
	}
	if len(entries) == 0 {
		// A conversation is read to its end: closed (its last harness run
		// said "ended") and the execution over. The node flushes a step's
		// relay before it reports the execution done, so nothing follows.
		if m != nil && m.state.Closed && afEnded(step.node.Status) {
			r.markDrained(exec)
			return m
		}
		// A step that ended a while ago with nothing left to read is not read
		// again: a plain step never has lines.
		if end := afEnd(step.node); afEnded(step.node.Status) && (m == nil || !m.state.Steerable) && !end.IsZero() && r.clock().Sub(end) > afDrainAfter {
			r.markDrained(exec)
		}
		return m
	}
	// THE RECORD IS KEYED BY (EXECUTION, SEQ). After a control plane restart
	// a node's replay can bring a batch this factory already kept, and a
	// resend can arrive beside newer entries: in seq order, every seq at or
	// below the kept one is skipped, so each lands once.
	slices.SortStableFunc(entries, func(a, b agentfield.RelayEntry) int { return cmp.Compare(a.Seq, b.Seq) })
	through := after
	var lines [][]byte
	// ONE STEP CAN HOLD SEVERAL HARNESS RUNS. Each codeaf process sends
	// "started" … "ended", and the harness's schema retry starts a second one
	// in the same execution, so one batch can carry the first run's "ended"
	// and the retry's "started". The LAST control entry, in seq order, is
	// where the step stands; "ended" alone never closes the record while the
	// execution is still running (the live run stranded a retry's 33 entries
	// that way).
	started, last := false, ""
	var asks []afHarnessAsk
	for _, e := range entries {
		if e.Seq <= through {
			continue // already kept: never twice
		}
		through = e.Seq
		switch e.Kind {
		case "started":
			started, last = true, "started"
		case "line":
			// A QUESTION THE STEP ASKS IS NOT A LINE OF ITS RECORD
			// (chat_once_live.go's onceAsker): it is kept beside it, put to
			// the job's manager and person, and answered over steer.
			if q, ok := afAskLineOf(e.Data); ok {
				q.Seq = e.Seq
				asks = append(asks, q)
				continue
			}
			lines = append(lines, append([]byte(nil), e.Data...))
		case "ended":
			last = "ended"
		}
		// "person" is the node saying a steer arrived; the record's own steer
		// line follows when codeaf reads it, so it is not written twice.
	}
	if m == nil && (started || len(lines) > 0) {
		m = r.mirror(it, exec, name, true)
	}
	if m == nil {
		// Nothing a conversation is made of: a plain step. Acked so the
		// control plane holds nothing for it.
		_ = client.RelayAck(ctx, exec, through)
		return nil
	}
	if err := m.append(lines, r.stepFolder(it)); err != nil {
		return m // unkept and unacked: the next reading asks from after again
	}
	switch last {
	case "started":
		m.state.Steerable, m.state.Closed = true, false
	case "ended":
		m.state.Steerable, m.state.Closed = false, true
		if afEnded(step.node.Status) {
			defer r.markDrained(exec)
		}
	}
	m.state.Asks = r.unanswered(it.ID, exec, afPendingAsks(m.state.Asks, asks))
	if afEnded(step.node.Status) {
		m.state.Asks = nil
	}
	m.state.Acked = through
	if err := m.save(); err != nil {
		return m
	}
	r.raiseAsks(client, it.ID, exec, m.state.Asks, place)
	// THE ACK FOLLOWS THE RECORD. A factory that dies between the two is asked
	// again from its record, skips those seqs, and acks then.
	if client.RelayAck(ctx, exec, through) == nil {
		m.cpAcked = through
	}
	if len(lines) > 0 && r.news != nil {
		r.news(m.file)
	}
	return m
}

// afRelayFile sits beside a mirrored step's transcript: which execution it is
// and how much of it is kept. It is WorkAF's own record of the relay, so it
// lives with the conversation, not in the run's memory.
const afRelayFile = "agentfield.json"

// afRelayState is afRelayFile.
type afRelayState struct {
	ExecutionID string `json:"execution_id"`
	Step        string `json:"step"`
	Job         int    `json:"job"`
	// Acked is the last relay seq this conversation has.
	Acked int64 `json:"acked"`
	// OriginCwd is the folder the node's record names as its cwd: the
	// step's paths are written against it on the node, so a reader can show
	// them relative to it (factory.job_chats' workspace_root). The record's
	// own header names this machine's folder instead (afLocalHeader).
	OriginCwd string `json:"origin_cwd,omitempty"`
	// Steerable is true from the run's "started" to its "ended": a codeaf
	// harness run working now.
	Steerable bool `json:"steerable"`
	// Closed is true when the last harness run's "ended" is kept: the record
	// is complete unless the execution starts another run (a schema retry).
	Closed bool `json:"closed,omitempty"`
	// Asks are the step's questions still waiting for an answer, kept here
	// so a factory that restarts asks them again rather than leaving the
	// step waiting for good.
	Asks []afHarnessAsk `json:"asks,omitempty"`
}

func afReadRelay(file string) (afRelayState, bool) {
	var s afRelayState
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), afRelayFile))
	if err != nil || json.Unmarshal(raw, &s) != nil || s.ExecutionID == "" {
		return s, false
	}
	return s, true
}

func (m *afMirror) save() error {
	raw, err := json.Marshal(m.state)
	if err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(m.file), afRelayFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// mirror is exec's conversation: the one this run made, or the one a step of
// the job already names, or, when make is set, a new one owned by the job.
func (r *afRemote) mirror(it factory.Item, exec, step string, make bool) *afMirror {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.files == nil {
		r.files = map[string]*afMirror{}
	}
	if m := r.files[exec]; m != nil {
		return m
	}
	if it.Stream != nil {
		for _, ph := range it.Stream.Phases {
			if ph.Chat == "" {
				continue
			}
			if s, ok := afReadRelay(ph.Chat); ok && s.ExecutionID == exec {
				m := &afMirror{file: ph.Chat, id: appAgentID(ph.Chat), header: afHasHeader(ph.Chat), state: s}
				r.files[exec] = m
				return m
			}
		}
	}
	if !make {
		return nil
	}
	// A STEP'S CONVERSATION WORKS IN THE JOB'S OWN EMPTY FOLDER. Its code ran
	// on the node, so it has nothing on this machine to work in, and the
	// engine's working directory — the codeaf home itself, for the desk — is
	// the one folder it must never have: every save of the chat swept it.
	where := r.stepFolder(it)
	if where == "" || factoryFolderRefusal(r.floor, where) != nil {
		return nil
	}
	bucket, err := v3ProjectDir(where)
	if err != nil {
		return nil
	}
	place, err := v3MintSession(bucket, where, where, false)
	if err != nil {
		return nil
	}
	file := place.Transcript()
	owner := factoryChatOwner{Root: chatKey(r.floor.Root()), Job: it.ID, Repo: it.Repo, Num: it.Num, Created: it.Created, Step: step}
	if raw, err := json.Marshal(owner); err == nil {
		_ = os.MkdirAll(filepath.Dir(file), 0o700)
		_ = os.WriteFile(filepath.Join(filepath.Dir(file), factoryOwnerFile), raw, 0o600)
	}
	m := &afMirror{file: file, id: place.ID(), state: afRelayState{ExecutionID: exec, Step: step, Job: it.ID}}
	// THE HEADER IS WRITTEN WITH THE FOLDER. A held chat opens this
	// conversation as soon as its step is listed, and an opener that finds
	// the record empty writes a header of its own — so a header left for the
	// first relayed line to bring would land second, and the record would
	// open twice. The node's own header is then skipped as a repeat.
	if os.WriteFile(file, append(afLocalHeader(nil, m.id, afHeaderCwd(file, where)), '\n'), 0o600) != nil {
		return nil
	}
	m.header = true
	if m.save() != nil {
		return nil
	}
	r.files[exec] = m
	return m
}

// stepFolder is the folder every step conversation of it works in: the job's
// own empty folder under the owning floor, "" when there is none to make.
func (r *afRemote) stepFolder(it factory.Item) string {
	dir, err := factoryJobFolder(r.floor, it.ID)
	if err != nil {
		return ""
	}
	return dir
}

func afHasHeader(file string) bool {
	info, err := os.Stat(file)
	return err == nil && info.Size() > 0
}

// append writes lines to the conversation. The record's own header names the
// node's folder and cwd, so it is replaced by this conversation's; every other
// line is written byte for byte.
func (m *afMirror) append(lines [][]byte, workspace string) error {
	if !m.header {
		// Something else may have opened the conversation since this mirror
		// was found, and opening an empty record writes its header.
		m.header = afHasHeader(m.file)
	}
	var buf bytes.Buffer
	for _, line := range lines {
		line = bytes.TrimRight(line, "\r\n")
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if afIsHeader(line) {
			var h struct {
				Cwd string `json:"cwd"`
			}
			if json.Unmarshal(line, &h) == nil && strings.TrimSpace(h.Cwd) != "" && m.state.OriginCwd == "" {
				m.state.OriginCwd = filepath.Clean(strings.TrimSpace(h.Cwd))
			}
			if m.header {
				continue
			}
			line = afLocalHeader(line, m.id, afHeaderCwd(m.file, workspace))
		} else if !m.header {
			// A record whose header was lost still opens as a conversation.
			buf.Write(afLocalHeader(nil, m.id, afHeaderCwd(m.file, workspace)))
			buf.WriteByte('\n')
		}
		m.header = true
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if buf.Len() == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(m.file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(m.file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func afIsHeader(line []byte) bool {
	var h struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(line, &h) == nil && h.Type == "session"
}

// afLocalHeader is the node's header with this conversation's id and cwd.
func afLocalHeader(line []byte, id, cwd string) []byte {
	h := map[string]any{"type": "session", "version": 1}
	if len(line) > 0 {
		_ = json.Unmarshal(line, &h)
	}
	h["id"], h["cwd"] = id, cwd
	if _, ok := h["timestamp"]; !ok {
		h["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
	}
	raw, _ := json.Marshal(h)
	return raw
}

// afHeaderCwd is the cwd a header in file names: none for a sealed cell's.
func afHeaderCwd(file, workspace string) string {
	if filepath.Base(filepath.Dir(file)) == ".cell" {
		return ""
	}
	return workspace
}

func afPhaseState(status string) factory.PhaseState {
	switch strings.ToLower(status) {
	case "running", "waiting":
		return factory.PhaseRunning
	case "succeeded", "completed", "success", "done":
		return factory.PhaseDone
	case "failed", "timeout", "timed_out", "error", "unknown", "not_found":
		return factory.PhaseFailed
	case "cancelled", "canceled":
		return factory.PhaseSkipped
	}
	return factory.PhasePending
}

func afEnded(status string) bool {
	switch afPhaseState(status) {
	case factory.PhaseDone, factory.PhaseFailed, factory.PhaseSkipped:
		return true
	}
	return false
}

func afSucceeded(status string) bool { return afPhaseState(status) == factory.PhaseDone }

func afTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// agentFieldConn is the host's control plane client now, and its node id.
func (h *appFactoryHost) agentFieldConn() (afClient, string, bool) {
	if afTestConn != nil {
		return afTestConn()
	}
	client, settings, ok := h.agentFieldNode().Client()
	if !ok || client == nil {
		return nil, "", false
	}
	return client, settings.NodeID, true
}

// afTestConn replaces the control plane in tests.
var afTestConn func() (afClient, string, bool)

// afTellNews tells a held step chat that its transcript grew, through the
// same stage news a native step's events tell: a boundary, so the chat reads
// the journal's new entries and says each one.
func afTellNews(file string) {
	tellStageNews(file, session.Event{Kind: session.EventAssistantDone})
}

// ── STEERING A MIRRORED STEP ────────────────────────────────────────────────

// afSteerTarget is the harness execution behind the conversation file, and
// whether it is working now; false when file is no AgentField step's.
func afSteerTarget(file string) (afRelayState, bool) {
	if strings.TrimSpace(file) == "" {
		return afRelayState{}, false
	}
	return afReadRelay(file)
}

// The refusals a steer to an AgentField step can meet, in a person's words.
const (
	afSteerEnded     = "this step has ended"
	afSteerNoFactory = "this factory is not connected to AgentField, so the step cannot be steered"
)

// agentFieldSteer sends a person's words to the AgentField run behind a, when
// a is a step an AgentField node ran. handled is false for every other
// conversation, which then takes the words as it always has. STEERING IS THE
// CODEAF HARNESS'S ALONE: only a harness step has a conversation here at all,
// and only while it is working is it steerable; the node refuses anything
// else, and that refusal is the person's answer.
func (b *appBackend) agentFieldSteer(a *appAgent, text string) (bool, error) {
	file := func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		return a.transcript
	}()
	state, ok := afSteerTarget(file)
	if !ok {
		return false, nil
	}
	if !state.Steerable {
		return true, appwire.Errorf(appwire.CodeConflict, afSteerEnded)
	}
	host := func() *appFactoryHost {
		b.local.mu.Lock()
		defer b.local.mu.Unlock()
		return b.local.host
	}()
	if host == nil {
		return true, appwire.Errorf(appwire.CodeConflict, afSteerNoFactory)
	}
	client, _, ok := host.agentFieldConn()
	if !ok {
		return true, appwire.Errorf(appwire.CodeConflict, afSteerNoFactory)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := client.Steer(ctx, state.ExecutionID, text); err != nil {
		return true, appwire.Errorf(appwire.CodeConflict, "%s", afSteerWords(err))
	}
	return true, nil
}

// afSteerWords is the refusal in a person's words: the control plane's own
// sentence when it gave one ("this step has ended", "the node did not take
// the note: …"), with the node's execution-speak said of the step.
func afSteerWords(err error) string {
	msg := err.Error()
	var refusal *agentfield.Error
	if errors.As(err, &refusal) && strings.TrimSpace(refusal.Message) != "" {
		msg = strings.TrimSpace(refusal.Message)
	}
	const nodeSays = "this execution is not running the codeaf harness, so it cannot be steered"
	if strings.Contains(msg, nodeSays) {
		return "this step is not running the codeaf harness, so it cannot be steered"
	}
	return msg
}

// ── factory.agentfield_run ──────────────────────────────────────────────────

// FactoryAgentFieldRun is a RunOn job's run as a tree, read from the job's own
// steps: each step under the one its parent names.
func (b *appBackend) FactoryAgentFieldRun(_ context.Context, p appwire.FactoryAgentFieldRunParams) (appwire.FactoryAgentFieldRun, error) {
	host, err := b.localHostOf(p.Factory)
	if err != nil {
		return appwire.FactoryAgentFieldRun{}, err
	}
	it, err := host.floor.Get(p.Job)
	if err != nil || strings.TrimSpace(it.RunOn) == "" {
		return appwire.FactoryAgentFieldRun{}, appwire.Errorf(appwire.CodeNotFound, "this job is not run on AgentField")
	}
	return afRunTree(it), nil
}

// afRunTree folds a RunOn job's flat steps into their tree.
func afRunTree(it factory.Item) appwire.FactoryAgentFieldRun {
	out := appwire.FactoryAgentFieldRun{Job: it.ID, Target: strings.TrimSpace(it.RunOn), Steps: []appwire.FactoryAgentFieldStep{}}
	phases := map[string]factory.Phase{}
	if it.Stream != nil {
		for _, ph := range it.Stream.Phases {
			phases[ph.Name] = ph
		}
		out.StartedAt, out.EndedAt = afWireTime(it.Stream.Started), afWireTime(it.Stream.Ended)
	}
	byName := map[string]*appwire.FactoryAgentFieldStep{}
	order := []string{}
	running := false
	for _, st := range it.Stages {
		ph := phases[st.Name]
		step := appwire.FactoryAgentFieldStep{Name: st.Name, Label: st.Label, Group: st.Group, State: afWireState(ph.State), Note: ph.Note, Children: []appwire.FactoryAgentFieldStep{}}
		step.StartedAt, step.EndedAt = afWireTime(ph.Started), afWireTime(ph.At)
		if chat := strings.TrimSpace(ph.Chat); chat != "" {
			step.Agent, step.Transcript = appAgentID(chat), afHasHeader(chat)
			if s, ok := afReadRelay(chat); ok {
				step.ExecutionID = s.ExecutionID
				step.Steerable = s.Steerable && step.State == "running"
			}
		}
		running = running || step.State == "running"
		byName[st.Name] = &step
		order = append(order, st.Name)
	}
	// Children are attached deepest first, so a parent carries its whole
	// subtree by the time it is attached itself.
	parent := map[string]string{}
	for _, st := range it.Stages {
		parent[st.Name] = st.Parent
	}
	depth := func(name string) int {
		d := 0
		for p := parent[name]; p != "" && d < len(order); p = parent[p] {
			d++
		}
		return d
	}
	byDepth := append([]string(nil), order...)
	sort.SliceStable(byDepth, func(i, j int) bool { return depth(byDepth[i]) > depth(byDepth[j]) })
	kids := map[string][]string{}
	for _, name := range order {
		if p := parent[name]; p != "" && byName[p] != nil {
			kids[p] = append(kids[p], name)
		}
	}
	for _, name := range byDepth {
		for _, k := range kids[name] {
			byName[name].Children = append(byName[name].Children, *byName[k])
		}
	}
	for _, name := range order {
		if p := parent[name]; p == "" || byName[p] == nil {
			out.Steps = append(out.Steps, *byName[name])
		}
	}
	switch {
	case it.State == factory.StateShipped:
		out.State = "done"
	case it.Failure != nil:
		out.State, out.Error = "failed", it.Failure.Detail
	case running:
		out.State = "running"
	case len(order) == 0:
		out.State = "queued"
	}
	return out
}

func afWireState(s factory.PhaseState) string {
	switch s {
	case factory.PhaseRunning, factory.PhaseWaiting:
		return "running"
	case factory.PhaseDone:
		return "done"
	case factory.PhaseFailed:
		return "failed"
	case factory.PhaseSkipped:
		return "cancelled"
	}
	return "queued"
}

func afWireTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

var _ appwire.FactoryAgentFieldRunner = (*appBackend)(nil)

// afWaitingForApproval is the control plane's status_reason on an execution
// paused for a person's approval (request-approval).
const afWaitingForApproval = "waiting_for_approval"

// waitOf is the run's pause for a person in this reading of its tree, nil
// when no execution of it waits for approval. The approval itself (the
// question, the whole body, the options) is read from the control plane when
// the pause is new and again every afApprovalEvery while it lasts, so a
// re-plan after "Ask for changes" replaces the body the person reads. A read
// that fails keeps what was last read: a control plane that does not answer
// is waited out, never a reason to drop the question.
func (r *afRemote) waitOf(ctx context.Context, client afClient, root agentfield.TreeNode, steps []afStep, prev *factory.AgentFieldRun, place afPlace) *factory.AgentFieldWait {
	exec, step, node := "", "", ""
	if afWaitsForApproval(root) {
		exec, step, node = root.ExecutionID, place.step, root.AgentNodeID
	}
	for _, s := range steps {
		if exec == "" && afWaitsForApproval(s.node) {
			exec, step, node = s.node.ExecutionID, s.name, s.node.AgentNodeID
		}
	}
	if exec == "" {
		return nil
	}
	var last *factory.AgentFieldWait
	if prev != nil && prev.Waiting != nil && prev.Waiting.Execution == exec {
		last = prev.Waiting
	}
	now := r.clock()
	fresh := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.asked == nil {
			r.asked = map[string]time.Time{}
		}
		fresh := last == nil || now.Sub(r.asked[exec]) >= afApprovalEvery
		if fresh {
			r.asked[exec] = now
		}
		return fresh
	}()
	if !fresh {
		return last
	}
	a, err := client.ApprovalStatus(ctx, exec)
	if err != nil {
		if last != nil {
			return last
		}
		return &factory.AgentFieldWait{Execution: exec, Step: step, Node: node, At: now}
	}
	if a.Status != "" && a.Status != "pending" {
		// Answered already; the tree has not caught up. Nothing to ask.
		return nil
	}
	w := &factory.AgentFieldWait{Execution: exec, Step: step, Node: node, RequestID: a.RequestID, Question: strings.TrimSpace(a.Question),
		Body: a.Body, Options: a.Options, Kind: a.Kind, URL: a.RequestURL, At: now}
	if last != nil && last.RequestID == w.RequestID && last.Body == w.Body && last.Question == w.Question {
		w.At = last.At
	}
	return w
}

func afWaitsForApproval(n agentfield.TreeNode) bool {
	return strings.EqualFold(n.Status, "waiting") && n.StatusReason != nil && strings.TrimSpace(*n.StatusReason) == afWaitingForApproval
}

// afReserved are the names a run under the agentfield step `step` may not
// take: the job's own steps, and the steps of its other agentfield runs.
func afReserved(it factory.Item, step string) []string {
	var out []string
	for _, st := range it.Stages {
		out = append(out, st.Name)
	}
	for name, r := range it.AgentFieldSteps {
		if name == step || r == nil {
			continue
		}
		for _, st := range r.Stages {
			out = append(out, st.Name)
		}
	}
	return out
}

// ── A HARNESS STEP'S QUESTION ───────────────────────────────────────────────

// afHarnessAsk is one question a codeaf harness step asked on its events
// (onceAskLine), as this factory keeps it until it is answered.
type afHarnessAsk struct {
	ID string `json:"id"`
	// Seq is the relay seq of the line that asked it: a step that starts
	// again (a schema retry) numbers its questions from ask-1 again, so the
	// id alone does not say which asking this is.
	Seq      int64    `json:"seq,omitempty"`
	Done     bool     `json:"done,omitempty"`
	Question string   `json:"question,omitempty"`
	Options  []string `json:"options,omitempty"`
	Pick     string   `json:"pick,omitempty"`
	// Person is the step's mark that only a person can answer it.
	Person bool `json:"person,omitempty"`
}

// afAskLineOf reads a relayed line that is a question or its taking down.
func afAskLineOf(data []byte) (afHarnessAsk, bool) {
	if !bytes.Contains(data, []byte(`"ask`)) {
		return afHarnessAsk{}, false
	}
	var line onceAskLine
	if json.Unmarshal(data, &line) != nil || line.ID == "" {
		return afHarnessAsk{}, false
	}
	switch line.Type {
	case "ask":
		return afHarnessAsk{ID: line.ID, Question: line.Question, Options: line.Options, Pick: line.Pick, Person: line.Person}, true
	case "ask_done":
		return afHarnessAsk{ID: line.ID, Done: true}, true
	}
	return afHarnessAsk{}, false
}

// afPendingAsks is pending with this batch's questions added and its taken
// down ones removed, in order.
func afPendingAsks(pending, batch []afHarnessAsk) []afHarnessAsk {
	for _, q := range batch {
		if q.Done {
			pending = slices.DeleteFunc(pending, func(p afHarnessAsk) bool { return p.ID == q.ID })
			continue
		}
		if !slices.ContainsFunc(pending, func(p afHarnessAsk) bool { return p.ID == q.ID }) {
			pending = append(pending, q)
		}
	}
	return pending
}

// afAnswerSteerTries is how often an answer is sent before it is given up.
const afAnswerSteerTries = 5

// raiseAsks puts each pending question of execution exec to the job — its
// manager first, then the person — and sends the answer back down the step's
// steer channel as an answer frame. A question taken down (answered by the
// step's own default, the run ended) is withdrawn from the job.
func (r *afRemote) raiseAsks(client afClient, job int, exec string, pending []afHarnessAsk, place afPlace) {
	prefix := strconv.Itoa(job) + "/" + exec + "/"
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asking == nil {
		r.asking = map[string]context.CancelFunc{}
	}
	live := map[string]bool{}
	for _, q := range pending {
		live[prefix+q.ID] = true
	}
	for key, cancel := range r.asking {
		if strings.HasPrefix(key, prefix) && !live[key] {
			cancel()
			delete(r.asking, key)
		}
	}
	if place.ask == nil || place.life == nil {
		return
	}
	for _, q := range pending {
		key := prefix + q.ID
		if _, on := r.asking[key]; on || r.answered[afAnsweredKey(job, exec, q)] {
			continue
		}
		ctx, cancel := context.WithCancel(place.life)
		r.asking[key] = cancel
		q := q
		guard.Go("agentfield/ask", func() {
			defer r.forgetAsk(key)
			said, err := place.ask(ctx, factory.Asked{Question: q.Question, Options: q.Options, Pick: q.Pick, Person: q.Person})
			if err != nil {
				// WITHDRAWN WHILE THE STEP GOES ON — taken down by the step,
				// or the run ended — the question comes off the job. A stop,
				// or a runner letting go (place.life over), leaves the job
				// to whoever ends it.
				if ctx.Err() != nil && place.life.Err() == nil {
					r.withdraw(job, q)
				}
				return
			}
			// ANSWERED IS ANSWERED, from the moment the answer is given:
			// the step's question stays among its asks until it reads the
			// steer, and every reading in between would put it to the job
			// again (live A+B run 2, job 78).
			r.markAnswered(job, exec, q)
			by, words := "person", said
			if w, ok := strings.CutPrefix(said, "the manager answered: "); ok {
				by, words = "manager", w
			} else if w, ok := strings.CutPrefix(said, "the person answered: "); ok {
				words = w
			}
			frame, _ := json.Marshal(onceAnswer{Answer: q.ID, Text: words, By: by})
			for try := 0; try < afAnswerSteerTries && ctx.Err() == nil; try++ {
				c := client
				if now, _, ok := r.conn(); ok {
					c = now
				}
				if c.Steer(ctx, exec, string(frame)) == nil {
					return
				}
				select {
				case <-ctx.Done():
				case <-time.After(time.Duration(try+1) * time.Second):
				}
			}
		})
	}
}

// afAnsweredKey names one asking of one harness question: its job, its
// execution, its id and the relay seq that asked it.
func afAnsweredKey(job int, exec string, q afHarnessAsk) string {
	return strconv.Itoa(job) + "/" + exec + "/" + q.ID + "@" + strconv.FormatInt(q.Seq, 10)
}

// markAnswered records that q was answered here.
func (r *afRemote) markAnswered(job int, exec string, q afHarnessAsk) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.answered == nil {
		r.answered = map[string]bool{}
	}
	r.answered[afAnsweredKey(job, exec, q)] = true
}

// unanswered is pending without the questions answered here.
func (r *afRemote) unanswered(job int, exec string, pending []afHarnessAsk) []afHarnessAsk {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.answered) == 0 {
		return pending
	}
	return slices.DeleteFunc(slices.Clone(pending), func(q afHarnessAsk) bool { return r.answered[afAnsweredKey(job, exec, q)] })
}

// withdraw takes q off the job, when it is still the question the job holds.
func (r *afRemote) withdraw(job int, q afHarnessAsk) {
	errSame := errors.New("unchanged")
	_ = r.items.Update(job, func(it *factory.Item) error {
		if !factoryrun.WithdrawAsk(it, q.Question, r.clock()) {
			return errSame
		}
		return nil
	})
}

// forgetAsk withdraws one question being put to the job.
func (r *afRemote) forgetAsk(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.asking[key]; ok {
		c()
		delete(r.asking, key)
	}
}

// dropAsks withdraws every question of job still being put to it.
func (r *afRemote) dropAsks(job int) {
	prefix := strconv.Itoa(job) + "/"
	r.mu.Lock()
	defer r.mu.Unlock()
	for key := range r.answered {
		if strings.HasPrefix(key, prefix) {
			delete(r.answered, key)
		}
	}
	for key, cancel := range r.asking {
		if strings.HasPrefix(key, prefix) {
			cancel()
			delete(r.asking, key)
		}
	}
}

// ── A CALL'S SUBJECT: which of several calls of one reasoner this is ─────────

// afSubjectRetry is how long a call whose input could not be read waits
// before it is read again.
const afSubjectRetry = 30 * time.Second

// afSubjectMost is how long a subject may be in a label, in characters.
const afSubjectMost = 48

// afNames is how each call of a run is named, by execution id: the label its
// reasoner declares, and the subject read from its input.
type afNames struct {
	labels, subjects map[string]string
}

// afNaming is one reasoner's declared label and fan-out path.
type afNaming struct{ label, fanout string }

// namesFor names every call in the run. A call's label is the one its
// reasoner declares on the control plane, else its name in words (afLabel).
// Its subject is the value at the input path its reasoner declares, else,
// for a reasoner called more than once, the input's own subject (afSubjectOf).
// Each input is read ONCE and kept; a reasoner called once with nothing
// declared needs none, because its label already says which it is.
func (r *afRemote) namesFor(ctx context.Context, client afClient, root agentfield.TreeNode) afNames {
	count := map[string]int{}
	var all []agentfield.TreeNode
	var walk func(n agentfield.TreeNode, node string)
	walk = func(n agentfield.TreeNode, node string) {
		for _, c := range n.Children {
			if c.AgentNodeID == "" {
				c.AgentNodeID = node
			}
			count[afReasoner(c)]++
			all = append(all, c)
			walk(c, c.AgentNodeID)
		}
	}
	walk(root, root.AgentNodeID)
	naming := r.namingFor(ctx, client, all)
	labels := map[string]string{}
	for _, c := range all {
		if d := naming[afNamingKey(c)]; d.label != "" {
			labels[c.ExecutionID] = d.label
		}
	}
	inputs, ok := client.(interface {
		ExecutionInput(context.Context, string) (json.RawMessage, error)
	})
	if !ok {
		return afNames{labels: labels}
	}
	now := r.clock()
	type want struct{ exec, fanout string }
	var need []want
	func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.subjects == nil {
			r.subjects, r.tried = map[string]string{}, map[string]time.Time{}
		}
		for _, c := range all {
			fanout := naming[afNamingKey(c)].fanout
			if (fanout == "" && count[afReasoner(c)] < 2) || c.ExecutionID == "" {
				continue
			}
			if _, have := r.subjects[c.ExecutionID]; have {
				continue
			}
			if at, ok := r.tried[c.ExecutionID]; ok && now.Sub(at) < afSubjectRetry {
				continue
			}
			r.tried[c.ExecutionID] = now
			need = append(need, want{c.ExecutionID, fanout})
		}
	}()
	got := map[string]string{}
	for _, w := range need {
		raw, err := inputs.ExecutionInput(ctx, w.exec)
		if err != nil {
			continue
		}
		subject := afPathValue(raw, w.fanout)
		if subject == "" {
			subject = afSubjectOf(raw)
		}
		got[w.exec] = subject
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for exec, s := range got {
		r.subjects[exec] = s
	}
	subjects := make(map[string]string, len(r.subjects))
	for exec, s := range r.subjects {
		subjects[exec] = s
	}
	return afNames{labels: labels, subjects: subjects}
}

// afNamingKey is the key a call's reasoner is declared under.
func afNamingKey(n agentfield.TreeNode) string {
	return n.AgentNodeID + "." + afReasoner(n)
}

// namingFor is every reasoner's declared naming the run's calls need, read
// from the control plane's node list once, and again only when a call names a
// reasoner the last read did not list, at most every afSubjectRetry. A client
// that cannot list nodes declares nothing.
func (r *afRemote) namingFor(ctx context.Context, client afClient, calls []agentfield.TreeNode) map[string]afNaming {
	lister, ok := client.(interface {
		Nodes(context.Context) ([]agentfield.NodeReasoners, error)
	})
	now := r.clock()
	read := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !ok || (!r.namingAt.IsZero() && now.Sub(r.namingAt) < afSubjectRetry) {
			return false
		}
		if r.naming == nil {
			return true
		}
		for _, c := range calls {
			if _, known := r.naming[afNamingKey(c)]; !known {
				return true
			}
		}
		return false
	}()
	if read {
		nodes, err := lister.Nodes(ctx)
		func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.namingAt = now
			if err != nil {
				return
			}
			r.naming = map[string]afNaming{}
			for _, n := range nodes {
				for _, re := range n.Reasoners {
					label, fanout := re.Naming()
					r.naming[n.ID+"."+re.ID] = afNaming{label, fanout}
				}
			}
		}()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]afNaming, len(r.naming))
	for k, v := range r.naming {
		out[k] = v
	}
	return out
}

// afPathValue is the short text at a dotted path of the input ("issue.title"),
// cut to afSubjectMost; "" for no path, no such field, or one that is not a
// line of text.
func afPathValue(raw json.RawMessage, path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	var cur any
	if json.Unmarshal(raw, &cur) != nil {
		return ""
	}
	for _, key := range strings.Split(path, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = obj[key]
	}
	s, ok := cur.(string)
	if !ok {
		return ""
	}
	return afCut(afFirstLine(s))
}

// afSubjectKeys are the input fields that name a call's subject, best first;
// afSummaryKeys are the fields whose first line summarises it when none does.
var (
	afSubjectKeys = []string{"subject", "topic", "title", "name", "option", "package", "repo"}
	afSummaryKeys = []string{"goal", "task", "summary", "description", "prompt", "question", "body"}
)

// afSubjectOf is the few words that tell one call of a reasoner from its
// siblings: a short subject, topic or name field of its input, or of an
// object in it ({"issue": {"title": …}}, {"option": {"name": …}}), else the
// first line of a summary field, cut to afSubjectMost. It is the guess for a
// reasoner that declares no fan-out path (afPathValue reads one that does).
// "" when the input says nothing short.
func afSubjectOf(raw json.RawMessage) string {
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil || len(in) == 0 {
		return ""
	}
	if s := afSubjectIn(in); s != "" {
		return s
	}
	for _, k := range afSubjectKeys {
		if obj, ok := in[k].(map[string]any); ok {
			if s := afSubjectIn(obj); s != "" {
				return s
			}
		}
	}
	for _, v := range in {
		if obj, ok := v.(map[string]any); ok {
			if s := afSubjectIn(obj); s != "" {
				return s
			}
		}
	}
	for _, k := range afSummaryKeys {
		if s, ok := in[k].(string); ok {
			if line := afFirstLine(s); line != "" {
				return afCut(line)
			}
		}
	}
	return ""
}

// afSubjectIn is the first short subject field of obj.
func afSubjectIn(obj map[string]any) string {
	for _, k := range afSubjectKeys {
		s, ok := obj[k].(string)
		if !ok {
			continue
		}
		if line := afFirstLine(s); line != "" && utf8.RuneCountInString(line) <= afSubjectMost*2 {
			return afCut(line)
		}
	}
	return ""
}

func afFirstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.Join(strings.Fields(strings.TrimLeft(s, "#*- ")), " ")
}

func afCut(s string) string {
	r := []rune(s)
	if len(r) <= afSubjectMost {
		return s
	}
	return strings.TrimSpace(string(r[:afSubjectMost-1])) + "…"
}

// afSubjectLabel is a call's label: its reasoner's words, then its subject —
// one word after a space ("Investigate goccy/go-json"), words after a dot
// ("Coder · add Len() to Ledger"). A subject the label already says is not
// said twice.
func afSubjectLabel(base, subject string) string {
	subject = strings.TrimSpace(subject)
	if subject == "" || strings.Contains(strings.ToLower(base), strings.ToLower(subject)) {
		return base
	}
	if !strings.ContainsAny(subject, " \t") {
		return base + " " + subject
	}
	return base + " · " + subject
}

// afFieldTypes is each input field's type as the target reasoner declares it,
// false when the control plane's nodes could not be read.
func afFieldTypes(ctx context.Context, client afClient, target string) (map[string]string, bool) {
	lister, ok := client.(interface {
		Nodes(context.Context) ([]agentfield.NodeReasoners, error)
	})
	if !ok {
		return nil, false
	}
	nodes, err := lister.Nodes(ctx)
	if err != nil {
		return nil, false
	}
	node, reasoner, _ := strings.Cut(target, ".")
	types := map[string]string{}
	for _, n := range nodes {
		if n.ID != node {
			continue
		}
		for _, r := range n.Reasoners {
			if r.ID == reasoner {
				for _, f := range afSchemaFields(r.InputSchema) {
					types[f.Name] = f.Type
				}
			}
		}
	}
	return types, true
}

// afHandAccess hands a reasoner that declares the model_access field its job's
// own access, so its model calls are the job's. It reads the reasoner's fields
// only when there is an access to hand.
func afHandAccess(ctx context.Context, client afClient, target string, input map[string]any) {
	if factoryModelAccess(ctx) == "" {
		return
	}
	if types, ok := afFieldTypes(ctx, client, target); ok {
		afGiveAccess(ctx, types, input)
	}
}

// afGiveAccess puts the job's own access in the model_access field, and its
// doors in the git_access field, when the reasoner's field types declare them.
func afGiveAccess(ctx context.Context, types map[string]string, input map[string]any) {
	if token := factoryModelAccess(ctx); token != "" && types[factoryModelAccessField] != "" {
		input[factoryModelAccessField] = token
	}
	if access, ok := ctx.Value(factoryGitAccessKey{}).(api.FactoryGitAccess); ok && types[factoryGitAccessField] != "" {
		input[factoryGitAccessField] = access
	}
}

// factoryGitAccessField is the input field a reasoner declares to be handed
// its job's doors ([api.FactoryGitAccess]) on the organization's server
// runner: its clone, fetch, push and GitHub API calls then go as the member
// who started the job, through the organization server, with the job's own
// access, and never with a shared GitHub token. The same field names the
// job's commit author, so the node's commits are by the job's person
// rather than by its image's default Git configuration.
const factoryGitAccessField = "git_access"

type factoryGitAccessKey struct{}

// withGitAccess is ctx carrying the job's doors for the step's node, when this
// is the server runner and the step's grant gave the job's own git access.
func (r *afRemote) withGitAccess(ctx context.Context, it factory.Item) context.Context {
	token, _ := ctx.Value(factoryJobGitAccessKey{}).(string)
	if r == nil || r.door == nil || token == "" {
		return ctx
	}
	name, email := factoryrun.GitIdentity(it)
	return context.WithValue(ctx, factoryGitAccessKey{}, api.FactoryGitAccess{
		GitURL:      factoryrun.JobDoorURL(r.door.Base, it.ID),
		APIURL:      factoryServerAPIURL(r.door.Base, it.ID),
		Username:    "x-access-token",
		Password:    token,
		Repo:        factory.RepoOf(it),
		AuthorName:  name,
		AuthorEmail: email,
	})
}

// afTypedInput is input with each value in the type the reasoner's input
// schema names for its field, when the control plane lists that schema: a
// number field gets a number ("12" is 12) and a string field a string (12 is
// "12"). A field the schema does not type, or a value that is not that type in
// any spelling, is sent as it is, and so is all of it when the schema cannot
// be read: the reasoner then says what it refuses.
func afTypedInput(ctx context.Context, client afClient, target string, input map[string]any) map[string]any {
	types, ok := afFieldTypes(ctx, client, target)
	if !ok {
		return input
	}
	afGiveAccess(ctx, types, input)
	for k, v := range input {
		switch types[k] {
		case "integer", "number":
			if s, ok := v.(string); ok {
				if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
					input[k] = n
				}
			}
		case "string":
			if n, ok := v.(int); ok {
				input[k] = strconv.Itoa(n)
			}
		case "boolean":
			if s, ok := v.(string); ok {
				if b, err := strconv.ParseBool(strings.TrimSpace(s)); err == nil {
					input[k] = b
				}
			}
		case "object", "array":
			// A pipeline writes an object field as JSON text:
			// config: '{"check_ci": false}'.
			if s, ok := v.(string); ok {
				var decoded any
				if json.Unmarshal([]byte(s), &decoded) == nil {
					input[k] = decoded
				}
			}
		}
	}
	return input
}

// ── THE PERSON'S ANSWER, CARRIED BY THE RUNNER THAT STARTED THE RUN ────────
//
// A person answers a run's pause on the factory that holds the job, from any
// desk attached to it; that factory keeps the decision and signals it here
// (lease SignalAgentField). THIS RUNNER STARTED THE RUN, so it holds the
// control plane's key and is the run's owner there, and it alone can answer
// as that owner. A decision the job already holds when this runner reads the
// pause again — after a restart of the factory, the runner or the desk — is
// sent then (owes), so no answer is lost between them.

// Answer is Options.AgentFieldAnswer: the person's decision d on job's run
// pause, sent to the control plane now. It is kept on this runner's copy of
// the job first, so this runner's own readings stop asking the question.
// SpendCapClear is the runner's Options.SpendCapClear: whether the caps that
// paused job now leave room for the quote they refused, asked of the
// organization's model door.
func (r *afRemote) SpendCapClear(ctx context.Context, job int, stop factory.SpendCapStop) (factory.SpendCapStop, error) {
	if r.meter == nil {
		return factory.SpendCapStop{}, nil
	}
	it, err := r.items.Get(job)
	if err != nil {
		return factory.SpendCapStop{}, err
	}
	return r.meter.capClear(ctx, it, stop)
}

func (r *afRemote) Answer(ctx context.Context, job int, d factory.AgentFieldDecision) error {
	client, _, ok := r.conn()
	if !ok {
		return errors.New(factoryrun.NoRemoteWords)
	}
	_ = r.items.Update(job, func(it *factory.Item) error {
		for _, run := range afRuns(it) {
			if !afRunHas(run, d.Execution) {
				continue
			}
			if factory.AgentFieldAnswerFor(run, d.Execution, d.RequestID) == nil {
				run.Decisions = append(run.Decisions, d)
			}
			if run.Waiting != nil && run.Waiting.Execution == d.Execution {
				run.Waiting = nil
			}
		}
		factoryrun.SyncAgentFieldWait(it, r.clock())
		return nil
	})
	return r.send(ctx, client, r.items, job, d)
}

// owes says the job already holds the person's answer to the pause w — so
// the pause is not asked again — and sends it to the control plane when it
// is due: at once the first time, then every afApprovalEvery while the
// control plane does not answer.
func (r *afRemote) owes(ctx context.Context, client afClient, jobs *store.Store, job int, run *factory.AgentFieldRun, w factory.AgentFieldWait) bool {
	d := factory.AgentFieldAnswerFor(run, w.Execution, w.RequestID)
	if d == nil {
		return false
	}
	if r.owedDue(w.Execution+"/"+w.RequestID, r.clock()) {
		_ = r.send(ctx, client, jobs, job, *d)
	}
	return true
}

// owedDue says an owed answer is due to be tried at now, and marks it tried.
func (r *afRemote) owedDue(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.owedAt == nil {
		r.owedAt = map[string]time.Time{}
	}
	if now.Sub(r.owedAt[key]) < afApprovalEvery {
		return false
	}
	r.owedAt[key] = now
	return true
}

// send carries d to the control plane as this node. The first answer
// standing already, from any door, is as good as this one taken. A refusal
// the control plane means is written on the run record, so the question
// stands again on the factory with its words; anything else is an error to
// try again.
func (r *afRemote) send(ctx context.Context, client afClient, jobs *store.Store, job int, d factory.AgentFieldDecision) error {
	var err error
	if by, ok := client.(interface {
		ResolveApprovalBy(ctx context.Context, execution, decision, reason, by string) error
	}); ok {
		err = by.ResolveApprovalBy(ctx, d.Execution, d.Decision, d.Words, d.By)
	} else {
		err = client.ResolveApproval(ctx, d.Execution, d.Decision, d.Words)
	}
	switch {
	case err == nil || errors.Is(err, agentfield.ErrAnsweredElsewhere):
		return nil
	case agentfield.Refused(err):
		at := r.clock()
		_ = jobs.Update(job, func(it *factory.Item) error {
			for _, run := range afRuns(it) {
				if afRunHas(run, d.Execution) {
					run.Refused = &factory.AgentFieldRefusal{RequestID: d.RequestID, Execution: d.Execution, Words: afAnswerError(err), At: at}
				}
			}
			return nil
		})
		return nil
	}
	return err
}

// afRunHas says execution is one of run's pauses: the one it waits on now,
// one it asked before, or one a person answered.
func afRunHas(run *factory.AgentFieldRun, execution string) bool {
	if run.Waiting != nil && run.Waiting.Execution == execution {
		return true
	}
	for _, a := range run.Asks {
		if a.Execution == execution {
			return true
		}
	}
	for _, d := range run.Decisions {
		if d.Execution == execution {
			return true
		}
	}
	return run.ExecutionID == execution
}
