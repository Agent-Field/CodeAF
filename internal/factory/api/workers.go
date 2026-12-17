package api

import (
	"maps"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// LiveCapacityHeader carries the live-capacity attestation on attach. A factory
// that predates it decodes the body strictly and would refuse an unknown JSON
// field with 422, but it never looks at headers, so the attestation travels
// here and an older factory simply does not hear it.
const LiveCapacityHeader = "X-Codeaf-Live-Capacity"

// WorkerCoresHeader carries the worker machine's logical CPU count on attach,
// in a header so a factory that predates it ignores it.
const WorkerCoresHeader = "X-Codeaf-Worker-Cores"

// WorkerSlotHeader carries which of its runner's slots a worker is
// ([WorkerAttach.Slot]) on attach, in a header so a factory that predates it
// ignores it rather than refusing the whole attach.
const WorkerSlotHeader = "X-Codeaf-Worker-Slot"

// LiveCapacityHeaderValue is the only value that attests; anything else is silence.
const LiveCapacityHeaderValue = "1"

// StepModelsHeader carries execution models beside a report, so older strict
// factories still receive its results and costs without an unknown JSON field.
const StepModelsHeader = "X-Codeaf-Step-Models"

// ModelSpendHeader carries the priced calls by model beside a report. The
// report body stays free of the field, so a factory older than it still
// accepts the cost and the results.
const ModelSpendHeader = "X-Codeaf-Model-Spend"

// StepChatsHeader publishes live chat identities without breaking older strict servers.
const StepChatsHeader = "X-Codeaf-Step-Chats"

// LeaseWithdrawnHeader marks a rejected lease as replaced by retry or manual
// control, so its worker cancels execution without reporting a person's Stop.
const LeaseWithdrawnHeader = "X-Codeaf-Lease-Withdrawn"

// LeaseStoppedHeader marks a rejected lease as ended by a person's Stop,
// distinct from an expired or handed-back hold.
const LeaseStoppedHeader = "X-Codeaf-Lease-Stopped"

// SignalAcksHeader opts into retained delivery. Its JSON IDs acknowledge handled
// signals; an older factory ignores the header and still receives an empty body.
const SignalAcksHeader = "X-Codeaf-Signal-Acks"

// QuotedRetryHeader attests that the pulling worker can enforce a retry model.
const QuotedRetryHeader = "X-Codeaf-Quoted-Retry"

// WorkerBindSessionHeader limits a registration to the life of its parent sign-in.
const WorkerBindSessionHeader = "X-Codeaf-Worker-Bind-Session"

// RunnerSessionPath is the passive liveness read for an app runner's parent.
const RunnerSessionPath = "/v1/runner/session"

// RunnerReleasePath ends app registrations for the calling session on one computer.
const RunnerReleasePath = "/v1/runner/release"

type RunnerRelease struct {
	Machine string `json:"machine"`
}

// RunnerSession confirms the device session without recording activity.
type RunnerSession struct {
	Factory   Factory `json:"factory"`
	SessionID string  `json:"session_id"`
}

// WorkerAttach names the machine and its person; consent to unassigned work
// is explicit and applies only to each named repository.
type WorkerAttach struct {
	BindSession bool   `json:"-"`
	Runner      string `json:"runner,omitempty"`
	Owner       string `json:"owner,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Slots       int    `json:"slots,omitempty"`
	// Slot is which of its runner's slots this worker is, one-based, so a
	// job it holds can say "slot 3". Zero is a worker that does not say
	// (an older one); above [MaxRunnerSlots] is refused. WorkerClient.Attach
	// sends it in [WorkerSlotHeader]; the server still reads it from the body
	// for direct callers.
	Slot int `json:"slot,omitempty"`
	// LiveCapacity attests that this worker re-reads its saved capacity and
	// changes its running slots to match. WorkerClient.Attach never writes it
	// into the body (see LiveCapacityHeader); the server still reads it from
	// the body for direct callers. Older workers never attest.
	LiveCapacity bool       `json:"live_capacity,omitempty"`
	Checkouts    []Checkout `json:"checkouts,omitempty"`
	Machine      string     `json:"machine,omitempty"`
	Name         string     `json:"name"`
	Handle       string     `json:"handle"`
	OS           string     `json:"os,omitempty"`
	// Cores is how many CPU cores the worker's machine has (hello
	// factory.runner_machine); zero is a worker that does not say. More than
	// [MaxRunnerCores] is refused.
	Cores int `json:"cores,omitempty"`
	// Model is the one model this worker runs every factory step on when its
	// person's Task models policy pins one (hello factory.runner_model);
	// empty when it routes each role itself. One line, at most
	// [MaxRunnerModel] bytes.
	Model           string          `json:"model,omitempty"`
	CodeafVersion   string          `json:"codeaf_version,omitempty"`
	TakesUnassigned map[string]bool `json:"takes_unassigned,omitempty"`
	// Needs is a runner state word naming what this worker lacks before it
	// can run a step, such as [RunnerNeedsProvider]; empty when it lacks
	// nothing. The factory leases nothing to a worker that needs something,
	// and its runner list shows that state instead of idle.
	Needs string `json:"needs,omitempty"`
}

// WorkerAttached returns the credential only at registration, so reads of
// the floor can never expose another machine's bearer secret.
type WorkerAttached struct {
	Factory    Factory `json:"factory"`
	WorkerID   string  `json:"worker_id"`
	RunnerID   string  `json:"runner_id"`
	Credential string  `json:"credential"`
	// Slots is the capacity the owner saved for this runner, which wins over
	// what the worker asked for. Older servers omit it.
	Slots int `json:"slots,omitempty"`
}

// WorkerMergeReviewHeader advertises a worker that verifies explicit review
// and the target branch against the forge before dispatch.
const WorkerMergeReviewHeader = "X-CodeAF-Worker-Reviewed-Merge"

// WorkerModelQuoteHeader advertises a worker's ability to enforce an approved job quote.
const WorkerModelQuoteHeader = "X-CodeAF-Worker-Model-Quote"

// WorkerReport carries incremental results. For table-bearing steps, Cost is
// newly incurred spending outside their tables. Legacy reports carry all newly
// incurred dollars in Cost; their result costs remain descriptive.
type WorkerReport struct {
	ModelQuote *factory.JobModelQuote `json:"model_quote,omitempty"`
	FollowUp   *factory.PRFollowUp    `json:"follow_up,omitempty"`
	Change     *factory.Change        `json:"change,omitempty"`
	ChangeBase string                 `json:"change_base,omitempty"`
	HeadCommit string                 `json:"head_commit,omitempty"`
	Publishing *factory.Publishing    `json:"publishing,omitempty"`
	Thread     []Message              `json:"thread,omitempty"`
	Delivered  []string               `json:"delivered,omitempty"`
	// Pipeline is the job's steps after the worker's runner reshaped them;
	// absent is no change. Only an approve step's presence is checked.
	Pipeline   []Step       `json:"pipeline,omitempty"`
	Steps      []StepReport `json:"steps,omitempty"`
	Log        []LogLine    `json:"log,omitempty"`
	Cost       float64      `json:"cost,omitempty"`
	Claims     []Claim      `json:"claims,omitempty"`
	Question   *Question    `json:"question,omitempty"`
	PR         *PR          `json:"pr,omitempty"`
	Publish    string       `json:"publish,omitempty"`
	CommentURL string       `json:"comment,omitempty"`
	Talk       string       `json:"talk,omitempty"`  // desk: the manager conversation the worker made
	Notes      []string     `json:"notes,omitempty"` // desk: sentences the run added to the job's notes
	Room       string       `json:"room,omitempty"`  // desk: the item team's id (Stream.Room), write-once
	// Merge is what the runner's merge did: merging, merged or failed.
	Merge *WorkerMerge `json:"merge,omitempty"`
	// StepConversations are finished rounds' step conversations
	// ([factory.StepConversation]), at most [factory.StepConversationsPerReport]
	// a report, sent only to a factory that admits them
	// ([ReportAdmits.StepConversations]).
	StepConversations []factory.StepConversation `json:"step_conversations,omitempty"`
	// StepMessages says which step messages the runner gave to their step's
	// conversation and which it could not ([factory.StepMessageReceipt]),
	// sent only to a factory that admits them ([ReportAdmits.StepMessages]).
	StepMessages []factory.StepMessageReceipt `json:"step_messages,omitempty"`
	// AgentField is a run_on job's AgentField run as the runner recorded it.
	AgentField *factory.AgentFieldRun `json:"agentfield,omitempty"`
	// AgentFieldSteps are the runs behind the job's agentfield steps, by step.
	AgentFieldSteps map[string]*factory.AgentFieldRun `json:"agentfield_steps,omitempty"`
	// Models is the report's model split. It is not part of the JSON body;
	// [ModelSpendHeader] carries it.
	Models []factory.ModelUse `json:"-"`
}

// WorkerMerge is [factory.MergeReport] on the wire.
type WorkerMerge struct {
	State string `json:"state"`
	SHA   string `json:"sha,omitempty"`
	Why   string `json:"why,omitempty"`
	PR    *PR    `json:"pr,omitempty"`
}

// StepReport carries the last round's full result without exposing Go names.
// rounds is every finished try. failure is set when this step errored.
type StepReport struct {
	SkipReason string          `json:"skip_reason,omitempty"`
	RoundCosts map[int]float64 `json:"round_costs,omitempty"`
	// RoundModelCosts is each round's dollars by answering model
	// ([factory.Phase.RoundModelCosts]), sent only to a factory that admits
	// them ([ReportAdmits.RoundModelCosts]).
	RoundModelCosts map[int]map[string]float64 `json:"round_model_costs,omitempty"`
	RoundLimit      int                        `json:"round_limit,omitempty"`
	Verification    *factory.StepVerification  `json:"verification,omitempty"`
	Chat            string                     `json:"chat,omitempty"`
	Name            string                     `json:"name"`
	Model           string                     `json:"model,omitempty"`
	State           string                     `json:"state,omitempty"`
	Round           int                        `json:"round,omitempty"`
	// StartedAt is when the step's latest round began on the worker; absent
	// leaves the factory's as it is.
	StartedAt *time.Time  `json:"started_at,omitempty"`
	Result    *StepResult `json:"result,omitempty"`
	Rounds    []RoundLine `json:"rounds,omitempty"`
	Failure   *Failure    `json:"failure,omitempty"`

	// Copies is a fanned-out step's copies ([factory.StepCopies]), sent only
	// to a factory that admits them ([ReportAdmits.StepCopies]).
	Copies *factory.StepCopies `json:"copies,omitempty"`
	// Checks is the checks the step ended this round ([factory.StepChecks]),
	// sent only to a factory that admits them ([ReportAdmits.StepChecks]).
	Checks *factory.StepChecks `json:"check_results,omitempty"`
}

// StepResult preserves the evidence that later steps need after a restart.
type StepResult struct {
	VerificationFailureKey string   `json:"verification_failure_key,omitempty"`
	UnchangedWriteBase     string   `json:"unchanged_write_base,omitempty"`
	Files                  []string `json:"files,omitzero"`
	PublishSummary         []string `json:"publish_summary,omitempty"`
	// Limitations are sent only to a factory that admits them
	// ([ReportAdmits.Limitations]).
	Limitations []string                `json:"limitations,omitempty"`
	Repair      *factory.CIRepairResult `json:"repair,omitempty"`
	Tests       *factory.TestCounts     `json:"tests,omitempty"`
	Done        bool                    `json:"done"`
	Findings    int                     `json:"findings,omitempty"`
	Claims      []Claim                 `json:"claims,omitempty"`
	Output      string                  `json:"output,omitempty"`
	Exit        int                     `json:"exit,omitempty"`
	Notes       []string                `json:"notes,omitempty"`
	Cost        float64                 `json:"cost,omitempty"`
	Chat        string                  `json:"chat,omitempty"`

	// Cases is each test the step's command named ([factory.TestCase]), sent
	// only to a factory that admits them ([ReportAdmits.TestCases]).
	Cases []factory.TestCase `json:"cases,omitempty"`
}

// stepResultWire is one step's report in the wire's words, both ways a
// report crosses: a worker's report of a round ([FromRunReport]) and the
// pull that hands a job to a worker ([WorkerJob]). [stageResultItem] reads it
// back. The model rides on the step itself (Step.Model on a pull,
// StepReport.Model on a worker report). A plan's edit never crosses (the
// runner applies it as the round ends, and the kept result drops it), nor do
// Reports and Inferred: they are folded into the round's summary line where
// the round ran, and that line crosses (steps[].rounds). Summary stays too: it is written
// onto the step's failure (Failure.Summary), which crosses only to a factory that admits it
// ([ReportAdmits.FailureSummaries]). A field added here is
// one a factory older than it refuses a worker's whole report for.
func stepResultWire(r factory.StageResult) *StepResult {
	return &StepResult{VerificationFailureKey: r.VerificationFailureKey, UnchangedWriteBase: r.UnchangedWriteBase, Files: r.Files, Repair: r.Repair, PublishSummary: r.PublishSummary, Limitations: r.Limitations, Tests: r.Tests, Cases: factory.CloneTestCases(r.Cases), Done: r.Done, Findings: r.Findings, Claims: mapList(r.Claims, fromClaim),
		Output: r.Output, Exit: r.Exit, Notes: r.Notes, Cost: r.Spent, Chat: r.Chat}
}

// stageResultItem is [stepResultWire] read back.
func stageResultItem(r StepResult) factory.StageResult {
	return factory.StageResult{VerificationFailureKey: r.VerificationFailureKey, UnchangedWriteBase: r.UnchangedWriteBase, Files: r.Files, Repair: r.Repair, PublishSummary: r.PublishSummary, Limitations: r.Limitations, Tests: r.Tests, Cases: factory.CloneTestCases(r.Cases), Done: r.Done, Findings: r.Findings, Claims: mapList(r.Claims, toClaim),
		Output: r.Output, Exit: r.Exit, Notes: r.Notes, Spent: r.Cost, Chat: r.Chat}
}

// WorkerJob is the job as the worker holding its lease pulls it: [FromItem],
// with each step that ran carrying its whole last report, and the factory's
// copy of the pipeline file it runs whole ([Job.PipelineCopy]).
//
// A RUNNER THAT TAKES A JOB ON MUST KNOW WHAT CAME BEFORE. A job moves to
// another machine when its worker goes away, and the runner there rebuilds
// every earlier step from the pulled job (internal/factory/run's revive). With only
// a step's result line it rebuilt a plan that said nothing of being done, no
// notes and no claims, so the steps after it were briefed that every earlier
// step was incomplete. The report is the pull's alone: a reader's job stays as
// it was, and the report's chat names a path on the runner's machine, which
// only the lease holder may read (serve's withholdChats).
func WorkerJob(it factory.Item) Job {
	j := FromItem(it)
	j.RoundCostTables, j.FailureSummaries, j.RoundSentBackBy, j.StepCopies = true, true, true, true
	j.StepChecks, j.TestCases, j.StepConversations = true, true, true
	j.StepMessages = true
	j.ClaimFiles = true
	j.Limitations = true
	j.UnchangedWrite = true
	j.RoundModelCosts = true
	j.CopyTests = true
	// The scopes are a reader's; a runner never reruns a step itself.
	j.RerunFrom = nil
	for i := range j.Context {
		j.Context[i].Markdown = it.Context[i].Markdown
	}
	// The runner runs the file the job carries, so it is sent whole here.
	j.PipelineCopy = it.PipelineCopy.Clone()
	// The runner makes the job's branch, so it is told how that starts.
	j.BranchPrefix = it.BranchPrefix
	// The read written before work is what every step is told the issue
	// asks, so the runner that holds the job is sent it.
	if v, ok := factory.FirstReadOf(it); ok {
		j.FirstRead = &v
	}
	if it.Stream == nil {
		return j
	}
	// The run's steps are its phases in order ([steps]), so the k-th step
	// in the run is the k-th phase; [unsteps] reads them back the same way.
	k := 0
	for i := range j.Steps {
		if !j.Steps[i].InRun {
			continue
		}
		if k < len(it.Stream.Phases) {
			j.Steps[i].RoundCosts = maps.Clone(it.Stream.Phases[k].RoundCosts)
			j.Steps[i].RoundModelCosts = factory.CloneRoundModelCosts(it.Stream.Phases[k].RoundModelCosts)
			j.Steps[i].RetryModel = it.Stream.Phases[k].RetryModel
			if r := it.Stream.Phases[k].Result; r != nil && it.Stream.Phases[k].State != factory.PhaseSkipped {
				j.Steps[i].Report = stepResultWire(*r)
			}
			if a := it.Stream.Phases[k].Accepted; a != nil {
				rec := *a
				j.Steps[i].Accepted = &rec
			}
		}
		k++
	}
	return j
}

// WorkerDone names the final product state; ready distinguishes proof that
// still needs a person from another open question.
type WorkerDone struct {
	// Reason travels with a refusal's completion even if its separate report failed.
	Reason string `json:"reason,omitempty"`
	State  string `json:"state,omitempty"`
	Ready  bool   `json:"ready,omitempty"`
}

// ToWorkerReport is the single vocabulary boundary for worker writes.
func ToWorkerReport(r WorkerReport) factory.RunReport {
	out := factory.RunReport{ModelQuote: r.ModelQuote, FollowUp: r.FollowUp, HeadCommit: r.HeadCommit, Publishing: r.Publishing, Change: r.Change, ChangeBase: r.ChangeBase, Thread: r.Thread, Delivered: r.Delivered, Cost: r.Cost, Claims: mapList(r.Claims, toClaim), Talk: r.Talk, Notes: r.Notes, Publish: r.Publish, CommentURL: r.CommentURL, Room: r.Room, Models: r.Models, AgentField: r.AgentField, AgentFieldSteps: r.AgentFieldSteps, Conversations: r.StepConversations, StepMessages: r.StepMessages}
	if r.Pipeline != nil {
		stages, stream := unsteps(Job{Steps: r.Pipeline, Desk: &JobDesk{Run: &Run{}}})
		out.Pipeline = &factory.PipelineChange{Stages: stages, Phases: stream.Phases}
	}
	for _, s := range r.Steps {
		stage := factory.StageReport{RoundCosts: maps.Clone(s.RoundCosts), RoundModelCosts: factory.CloneRoundModelCosts(s.RoundModelCosts), Name: s.Name, Chat: s.Chat, SkipReason: s.SkipReason, State: factory.PhaseState(s.State), Round: s.Round, RoundLimit: s.RoundLimit, Verification: s.Verification, Failure: failureItem(s.Failure), Rounds: roundsItem(s.Rounds), Copies: s.Copies, Checks: s.Checks}
		if s.StartedAt != nil {
			stage.Started = *s.StartedAt
		}
		if res := s.Result; res != nil {
			item := stageResultItem(*res)
			item.Model = s.Model
			stage.Result = &item
		}
		out.Stages = append(out.Stages, stage)
	}
	for _, l := range r.Log {
		out.Log = append(out.Log, factory.LogLine{At: l.At, Tone: l.Tone, Text: l.Text})
	}
	if q := r.Question; q != nil {
		out.Question = &factory.Asked{Stage: q.FromStep, Question: q.Text, Options: q.Options, Pick: q.Pick, Why: q.Why, Person: q.Person}
		if q.At != nil {
			out.Question.At = *q.At
		}
		out.QuestionKind = q.Kind
	}
	out.PR = toPR(r.PR)
	if m := r.Merge; m != nil {
		out.Merge = &factory.MergeReport{State: m.State, SHA: m.SHA, Why: m.Why, PR: toPR(m.PR)}
	}
	return out
}

// ReportAdmits is what the factory that handed out a job said a worker's report
// may carry beyond the established body. Each field is one the factory set on
// the pulled job; a factory too old to set it reads reports strictly, so A FIELD
// IT DID NOT ADMIT IS LEFT OFF rather than sent for it to refuse the whole report.
type ReportAdmits struct {
	// RoundCostTables is [Job.RoundCostTables]: per-round spending tables.
	RoundCostTables bool
	// FailureSummaries is [Job.FailureSummaries]: a failure's one-line summary.
	FailureSummaries bool
	// SentBackBy is [Job.RoundSentBackBy]: which step sent a try back.
	SentBackBy bool
	// StepCopies is [Job.StepCopies]: a fanned-out step's copies.
	StepCopies bool
	// CopyTests is [Job.CopyTests]: each copy's row in a step's copies.
	CopyTests bool
	// StepChecks is [Job.StepChecks]: the checks a step ended this round.
	StepChecks bool
	// TestCases is [Job.TestCases]: a step result's test cases.
	TestCases bool
	// StepConversations is [Job.StepConversations]: finished rounds' step
	// conversations.
	StepConversations bool
	// StepMessages is [Job.StepMessages]: receipts for step messages.
	StepMessages bool
	// RoundModelCosts is [Job.RoundModelCosts]: a step's round costs by
	// answering model.
	RoundModelCosts bool
	// ClaimFiles is [Job.ClaimFiles]: claims' evidence files, whose bytes
	// the worker hands over before the report that names them.
	ClaimFiles bool
	// Limitations is [Job.Limitations]: what a step could not check here.
	Limitations bool
	// UnchangedWrite admits the runner's comparison against the run's base.
	UnchangedWrite bool
}

// ReportAdmits reads the admissions off a pulled job.
func (j Job) ReportAdmits() ReportAdmits {
	return ReportAdmits{RoundCostTables: j.RoundCostTables, FailureSummaries: j.FailureSummaries, SentBackBy: j.RoundSentBackBy, StepCopies: j.StepCopies, StepChecks: j.StepChecks, TestCases: j.TestCases, StepConversations: j.StepConversations, RoundModelCosts: j.RoundModelCosts, StepMessages: j.StepMessages, CopyTests: j.CopyTests, ClaimFiles: j.ClaimFiles, Limitations: j.Limitations, UnchangedWrite: j.UnchangedWrite}
}

// FromRunReport is the worker's half of the same boundary: what its runner
// wrote, in the wire's words, limited to what the factory admitted ([ReportAdmits];
// none given admits nothing). Without table admission, Cost includes table
// spending; incremental delivery replaces it with the full job-spend delta from
// its acknowledged snapshot.
func FromRunReport(r factory.RunReport, admits ...ReportAdmits) WorkerReport {
	var admit ReportAdmits
	if len(admits) > 0 {
		admit = admits[0]
	}
	acceptsTables := admit.RoundCostTables
	out := WorkerReport{ModelQuote: r.ModelQuote, FollowUp: r.FollowUp, HeadCommit: r.HeadCommit, Publishing: r.Publishing, Change: r.Change, ChangeBase: r.ChangeBase, Thread: r.Thread, Delivered: r.Delivered, Cost: r.Cost, Claims: mapList(r.Claims, fromClaim), Talk: r.Talk, Notes: r.Notes,
		Log: mapList(r.Log, fromLog), Publish: r.Publish, CommentURL: r.CommentURL, Room: r.Room, Models: r.Models, AgentField: r.AgentField, AgentFieldSteps: r.AgentFieldSteps}
	// Keep the existing log vocabulary on the worker wire.
	for i := range out.Log {
		if out.Log[i].Kind == "tool" {
			out.Log[i].Tone = "tool"
		}
		out.Log[i].Kind = ""
	}
	if p := r.Pipeline; p != nil {
		out.Pipeline = steps(factory.Item{Stages: p.Stages, Stream: &factory.Stream{Phases: p.Phases}})
	}
	for _, s := range r.Stages {
		step := StepReport{RoundCosts: maps.Clone(s.RoundCosts), Name: s.Name, Chat: s.Chat, SkipReason: s.SkipReason, State: string(s.State), Round: s.Round, RoundLimit: s.RoundLimit, Verification: s.Verification, StartedAt: timeOrNil(s.Started), Failure: failureWireOrNil(s.Failure), Rounds: roundsWire(s.Rounds), Copies: s.Copies, Checks: s.Checks}
		if res := s.Result; res != nil {
			step.Result = stepResultWire(*res)
			if !admit.UnchangedWrite {
				step.Result.UnchangedWriteBase = ""
			}
			step.Model = res.Model
		}
		if acceptsTables && admit.RoundModelCosts {
			step.RoundModelCosts = factory.CloneRoundModelCosts(s.RoundModelCosts)
		}
		if !acceptsTables {
			// Keep the established body for strict older factories.
			for _, spent := range step.RoundCosts {
				out.Cost += spent
			}
			step.RoundCosts = nil
		}
		out.Steps = append(out.Steps, step)
	}
	withoutTryResults(out.Pipeline, out.Steps)
	if !admit.SentBackBy {
		// Keep the established round lines for strict older factories.
		for i := range out.Pipeline {
			clearSentBackBy(out.Pipeline[i].Rounds)
		}
		for i := range out.Steps {
			clearSentBackBy(out.Steps[i].Rounds)
		}
	}
	if admit.StepConversations && len(r.Conversations) > 0 {
		out.StepConversations = r.Conversations
	}
	if admit.StepMessages && len(r.StepMessages) > 0 {
		out.StepMessages = r.StepMessages
	}
	if !admit.ClaimFiles {
		// Keep the established evidence body for strict older factories.
		withoutClaimFiles(out.Claims)
		for i := range out.Steps {
			if res := out.Steps[i].Result; res != nil {
				withoutClaimFiles(res.Claims)
			}
		}
		for i := range out.Pipeline {
			if res := out.Pipeline[i].Report; res != nil {
				withoutClaimFiles(res.Claims)
			}
		}
	}
	if !admit.Limitations {
		// Keep the established result body for strict older factories.
		for i := range out.Steps {
			if res := out.Steps[i].Result; res != nil {
				res.Limitations = nil
			}
		}
		for i := range out.Pipeline {
			if res := out.Pipeline[i].Report; res != nil {
				res.Limitations = nil
			}
		}
	}
	if !admit.TestCases {
		// Keep the established result body for strict older factories.
		for i := range out.Steps {
			if res := out.Steps[i].Result; res != nil {
				res.Cases = nil
			}
		}
	}
	if !admit.StepChecks {
		// Keep the established step body for strict older factories.
		for i := range out.Pipeline {
			out.Pipeline[i].CheckResults = nil
		}
		for i := range out.Steps {
			out.Steps[i].Checks = nil
		}
	}
	if !admit.StepCopies {
		// Keep the established step body for strict older factories.
		for i := range out.Pipeline {
			out.Pipeline[i].Copies = nil
		}
		for i := range out.Steps {
			out.Steps[i].Copies = nil
		}
	}
	if !admit.CopyTests {
		// Keep the established copies body for strict older factories. The
		// copies are copied first: the report's steps share them with the run.
		for i := range out.Pipeline {
			out.Pipeline[i].Copies = withoutCopyRows(out.Pipeline[i].Copies)
		}
		for i := range out.Steps {
			out.Steps[i].Copies = withoutCopyRows(out.Steps[i].Copies)
		}
	}
	if !admit.FailureSummaries {
		// Keep the established failure body for strict older factories.
		for i := range out.Pipeline {
			out.Pipeline[i].Failure = withoutSummary(out.Pipeline[i].Failure)
		}
		for i := range out.Steps {
			out.Steps[i].Failure = withoutSummary(out.Steps[i].Failure)
		}
	}
	if q := r.Question; q != nil {
		out.Question = &Question{FromStep: q.Stage, Text: q.Question, Options: q.Options, Pick: q.Pick, Why: q.Why, Kind: r.QuestionKind, At: timeOrNil(q.At)}
	}
	out.PR = fromPR(r.PR)
	withoutReadPRFacts(out.PR)
	if m := r.Merge; m != nil {
		out.Merge = &WorkerMerge{State: m.State, SHA: m.SHA, Why: m.Why, PR: fromPR(m.PR)}
		withoutReadPRFacts(out.Merge.PR)
	}
	return out
}

// ToWorkerState recognizes only final states; unknown input must not fall
// through to the codec's forward-compatible read behavior.
func ToWorkerState(d WorkerDone) (factory.State, bool) {
	if d.State == "" {
		return factory.StateLanded, !d.Ready
	}
	if d.Ready {
		return factory.StateLanded, d.State == StateNeedsYou
	}
	switch d.State {
	case StateBacklog, StateNeedsYou, StateDone, StateDropped:
		return stateBack[d.State], true
	default:
		return "", false
	}
}

// WorkerPull is the worker's only execution door; the lease identifies a
// particular hold, distinct from the job that may run again later.
type WorkerPull struct {
	// A team service can resolve actionable verification findings once.
	ManageFindings bool        `json:"manage_findings,omitempty"`
	Factory        Factory     `json:"factory"`
	Lease          WorkerLease `json:"lease"`
	Job            Job         `json:"job"`
	// Signals are verbs left for the job before it was pulled (a recheck).
	Signals []WorkerSignal `json:"signals,omitempty"`
}

// WorkerHeartbeat answers a heartbeat: the renewed lease, and every verb a
// person asked of the job since the last one. This is the whole of the
// server-to-worker channel (ARCHITECTURE §4).
type WorkerHeartbeat struct {
	Factory Factory        `json:"factory"`
	Lease   WorkerLease    `json:"lease"`
	Signals []WorkerSignal `json:"signals,omitempty"`
}

// WorkerSignal is one verb for the worker's runner: hold (yes is on), answer
// (yes, words), steer (words), recheck, budget, model, reply, publish, merge
// or stop (internal/factory/lease's Signal* names).
type WorkerSignal struct {
	Delivery      string            `json:"delivery,omitempty"`
	PublishAnyway *factory.Approval `json:"publish_anyway,omitempty"`
	Automatic     *bool             `json:"automatic,omitempty"`
	Budget        float64           `json:"budget,omitempty"`
	ID            string            `json:"id,omitempty"`
	Verb          string            `json:"verb"`
	Yes           bool              `json:"yes,omitempty"`
	Words         string            `json:"words,omitempty"`
	// Execution, Decision and By are an AgentField answer's (lease
	// SignalAgentField): the waiting execution, the control plane's word
	// for the answer, and the handle of the person who gave it.
	Execution string `json:"execution,omitempty"`
	Decision  string `json:"decision,omitempty"`
	By        string `json:"by,omitempty"`
	// Step and Round identify the attempt a step_message signal is for.
	Step  string `json:"step,omitempty"`
	Round int    `json:"round,omitempty"`
}

type WorkerLease struct {
	Runner     string    `json:"runner,omitempty"`
	Owner      string    `json:"owner,omitempty"`
	ThreadOnly bool      `json:"thread_only,omitempty"`
	StopOnly   bool      `json:"stop_only,omitempty"`
	ID         string    `json:"id"`
	Job        int       `json:"job"`
	Worker     string    `json:"worker"`
	Machine    string    `json:"machine,omitempty"`
	Handle     string    `json:"handle"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// withoutSummary is a copy of f with no one-line summary, so the caller's
// failure is never changed under it.
func withoutSummary(f *Failure) *Failure {
	if f == nil || f.Summary == "" {
		return f
	}
	c := *f
	c.Summary = ""
	return &c
}

// withoutCopyRows is c without each copy's row, a copy so the step it came
// from keeps its rows.
func withoutCopyRows(c *factory.StepCopies) *factory.StepCopies {
	if c == nil || c.Each == nil {
		return c
	}
	out := *c
	out.Each = nil
	return &out
}

// withoutClaimFiles takes the files out of wire claims. Each claim's evidence
// is the wire's own ([fromClaim]), so nothing of the run's is written through.
func withoutClaimFiles(claims []Claim) {
	for i := range claims {
		if e := claims[i].Evidence; e != nil {
			e.Files = nil
		}
	}
}
