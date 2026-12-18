package factory

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
)

// Needs-you kinds on the wire. ADDING A KIND IS A DELIBERATE CHANGE: add it
// here and to TestNeedsYouKindsContractTwo in the same commit. The queue groups
// jobs by this list, in this order.
const (
	NeedsApproveStart = "approve_start"
	NeedsApprovePlan  = "approve_plan"
	// NeedsApproveStep is Manual's hold before a step's first round: the step
	// is next and waits for the person to go on ([StepHold]). It is not a plan
	// approval, so it has a kind of its own.
	NeedsApproveStep   = "approve_step"
	NeedsApproveProof  = "approve_proof"
	NeedsQuestion      = "question"
	NeedsRunnerOffline = "runner_offline"
	NeedsSpendingLimit = "budget"
	NeedsOutOfAttempts = "out_of_rounds"
	NeedsPublishFailed = "publish_failed"
	// Persisted question kinds keep their bytes across wire contracts.
	QKindSpendStopped = "spend_stopped"
	// QKindStep is a step's question the person holds, and the wire's kind
	// for it (appwire's factory.job_answer answers it by that kind).
	QKindStep             = "step"
	QKindOutOfAttempts    = "out_of_attempts"
	NeedsFailed           = "failed"
	NeedsChangesRequested = "changes_requested"
	NeedsConflict         = "conflict"
	WhoAnyoneWithRepo     = "anyone_with_repo"
	WhoJobPerson          = "job_person"
	// WhoApprover is an approval that names who it waits on (Stage.Who).
	WhoApprover        = "approver"
	QuestionText       = "text"
	AskYesNo           = "yes_no"
	AskOptions         = "options"
	ChoiceContinue     = "continue"
	ChoiceTryOnceMore  = "try_once_more"
	ChoiceSendBack     = "send_back"
	ChoiceCancel       = "cancel_job"
	CodeToolError      = "tool_error"
	CodeProviderError  = "provider_error"
	CodeCrash          = "crash"
	CodeMachineLost    = "machine_lost"
	CodeTransportError = "transport_error"
	// CodeStopped is a person's stop that cut a step, by the step's own Stop
	// or the whole job's: the job and that step both say it was stopped.
	CodeStopped     = "stopped"
	FailureRequeued = "requeued"
	FailureStopped  = "stopped"
	// RoundLinesMost is how many per-round lines one step keeps. A loop's
	// own max is the bound when it is smaller. The list cannot grow with a
	// report that names a huge round.
	RoundLinesMost     = 32
	LinkExpired        = "expired"
	LinkRevoked        = "revoked"
	LinkUnknown        = "unknown"
	ReasonNotJobPerson = "not_job_person"
	// ReasonNotApprover refuses an approval to anyone but whom it names.
	ReasonNotApprover = "not_approver"
	AskApp            = "app"
	AskTUI            = "tui"
	CurrencyUSD       = "USD"
)

// NeedsYouKinds is the whole enum, in the order the queue groups by.
var NeedsYouKinds = []string{
	NeedsApproveStart,
	NeedsApprovePlan,
	NeedsApproveStep,
	NeedsApproveProof,
	NeedsQuestion,
	NeedsSpendingLimit,
	NeedsOutOfAttempts,
	NeedsPublishFailed,
	NeedsRunnerOffline,
	NeedsFailed,
	NeedsChangesRequested,
	NeedsConflict,
}

// OutOfAttemptOptions are the only answers when a step used its rounds
// without its until holding. try_once_more runs one more round, send_back
// returns to the previous step with a reason, and cancel_job stops the job.
var OutOfAttemptOptions = []string{ChoiceTryOnceMore, ChoiceSendBack, ChoiceCancel}

// JobAsk is the person's own words for a job that did not start from a
// GitHub issue. A job that did keeps the issue on the wire and leaves this
// empty, so the two cannot be stored twice.
type JobAsk struct {
	Text    string     `json:",omitempty"`
	By      string     `json:",omitempty"`
	At      time.Time  `json:",omitempty"`
	Source  string     `json:",omitempty"` // app, tui or hand-off
	FromRef *SourceRef `json:",omitempty"`
}

// SourceRef links a hand-off back to its originating agent.
type SourceRef struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Failure is a step that errored. It is not a question and it does not wait
// for an answer. Next is requeued when the machine was lost, and stopped
// when the step itself errored. Attempts is how many tries that step had
// already made. Machine is the one that was holding the work.
type Failure struct {
	Step     string `json:",omitempty"`
	Code     string `json:",omitempty"`
	Detail   string `json:",omitempty"`
	Attempts int    `json:",omitempty"`
	Machine  string `json:",omitempty"`
	Next     string `json:",omitempty"`
	// Summary is the failure in one line a person reads first, at most
	// [FailureSummaryMost] characters: the step's own when it gave one
	// ([StageResult.Summary]), else one the job's manager wrote from Detail
	// ([FailureSummary]). "" until either exists; Detail stays whole.
	Summary string    `json:",omitempty"`
	At      time.Time `json:",omitempty"`
}

// RoundLine is one finished try of a loop step. The step keeps one line per
// round, bounded by RoundCap, so out of attempts can show what each try did.
//
// Started and Chat are when that try began and the conversation it ran in, so
// a surface can draw and open an earlier round as it does the latest. A line
// written before they were recorded has neither, and Chat is empty for a step
// that is not a conversation (a check).
type RoundLine struct {
	// Rejected means the round ended without meeting its completion rule.
	// Absent on older records, whose outcome must not be inferred from prose.
	Rejected bool      `json:",omitempty"`
	Round    int       `json:",omitempty"`
	Summary  string    `json:",omitempty"`
	At       time.Time `json:",omitempty"`
	Started  time.Time `json:",omitempty"`
	Chat     string    `json:",omitempty"`
	// Result and Reason are how the try ended ([TryResult]): its rule's word
	// (clean, not clean, green, proven, blocked…) and a counted reason ("2
	// findings"). A failure closed on retry says stopped, interrupted or failed
	// from its failure code. Absent on older tries, whose outcome must not be
	// guessed from their summary.
	Result string `json:",omitempty"`
	Reason string `json:",omitempty"`
	// SentBackBy is the step that sent this try's work back for another
	// round: an approve step answered no, or a failing check ([MarkSentBack]).
	// Absent on a try nothing sent back, and on tries recorded before it was
	// kept, which a surface never guesses.
	SentBackBy string `json:",omitempty"`
	// Tests is the counts this try's check command reported ([TestCounts]),
	// absent when it reported none and on tries recorded before it was kept.
	Tests *TestCounts `json:",omitempty"`
	// Cases is each test this try's check command named ([TestCase]),
	// absent when it named none and on tries recorded before they were kept.
	Cases []TestCase `json:",omitempty"`
}

// MarkSentBack records that the step named by sent ph's try round back for
// another round. Only a try the step already has a line for is marked: a
// line is never made up for a try nobody recorded.
func MarkSentBack(ph *Phase, round int, by string) {
	if ph == nil || by == "" {
		return
	}
	for i := len(ph.Rounds) - 1; i >= 0; i-- {
		if ph.Rounds[i].Round == round {
			ph.Rounds[i].SentBackBy = by
			return
		}
	}
}

// Acts is who may use each verb on this job. It is computed for one caller.
// The job's person may approve, run again, cancel the job and retry
// publishing. A plain question and a reply are anyone who can see the repo.
// Spending and out of attempts are the job's person, and that is Answer.
// AssignToMe is an unassigned job. A job with no person yet is open to the
// caller for the job-person verbs.
type Acts struct {
	Approve      bool
	RunAgain     bool
	CancelJob    bool
	RetryPublish bool
	Answer       bool
	AssignToMe   bool
	Reply        bool
}

// JobBudgetSteps are the standard absolute job budgets, in ascending US dollars.
// They are SUGGESTIONS — the chips a picker offers and the ladder [NextJobCap]
// climbs — never the only amounts a person may choose: [CheckJobBudget] takes
// any amount from [MinJobBudget] up.
func JobBudgetSteps() []float64 {
	return []float64{5, 10, 20, 30}
}

// MinJobBudget is the smallest budget a job may be given, in US dollars. It is
// THE ONE SOURCE of that figure: every door that checks a job's budget, and
// every refusal that names the floor, reads it from here.
const MinJobBudget = 1.0

// ErrJobBudgetTooSmall is the plain refusal for an amount under [MinJobBudget],
// a negative one, or one that is not a number at all.
var ErrJobBudgetTooSmall = errors.New("A job's budget is at least " + budgetDollars(MinJobBudget) + ".")

// budgetDollars spells an amount the way the budget refusals do: whole dollars
// without cents ("$1"), anything else to the cent ("$1.50").
func budgetDollars(usd float64) string {
	if usd == math.Trunc(usd) {
		return "$" + strconv.FormatFloat(usd, 'f', 0, 64)
	}
	return "$" + strconv.FormatFloat(usd, 'f', 2, 64)
}

// CheckJobBudget accepts any amount from [MinJobBudget] up, to the cent, and
// answers it rounded to whole cents. The owner's call (2026-11-17) is that a
// job's budget is any amount from $1 as well as the presets, so the presets
// are not checked here. NaN and infinities are refused with the same words,
// because a person who typed one meant no amount a job can be held to.
func CheckJobBudget(usd float64) (float64, error) {
	if math.IsNaN(usd) || math.IsInf(usd, 0) || usd < MinJobBudget {
		return 0, ErrJobBudgetTooSmall
	}
	return math.Round(usd*100) / 100, nil
}

// NextJobCap chooses the smallest standard budget above recorded spending,
// then doubles the current cap until it covers that spending.
func NextJobCap(it Item) float64 {
	spent := JobLifetimeSpent(it)
	steps := JobBudgetSteps()
	for _, budget := range steps {
		if budget > spent {
			return budget
		}
	}
	next := it.Cap * 2
	if next <= 0 {
		next = steps[len(steps)-1] * 2
	}
	for next <= spent {
		next *= 2
	}
	return next
}

// ContinueJob raises this job's cap to NextJobCap when the spend has already
// reached it. It assigns the next ceiling, so a second caller that already
// sees the raised cap leaves it alone.
func ContinueJob(it *Item) bool {
	if it == nil || it.Cap <= 0 || JobLifetimeSpent(*it) < it.Cap {
		return false
	}
	it.Cap = NextJobCap(*it)
	return true
}

// IsContinue is the spending answer: the word continue, or yes with no other
// words. Stop and cancel do not raise the cap.
func IsContinue(yes bool, words string) bool {
	switch strings.ToLower(strings.TrimSpace(words)) {
	case ChoiceContinue, "yes":
		return true
	case "stop", "no", ChoiceCancel:
		return false
	default:
		return yes && strings.TrimSpace(words) == ""
	}
}

// OutOfAttemptsChoice reads a person's answer to a step that used its rounds.
// yes, or the word try_once_more, runs one more round, and try_once_more:
// with words after it runs that round with them as its instructions
// ([RoundNote]). send_back returns to the previous step. accept takes the
// step as it stands, where the job offers it ([OffersAccept]). Anything else
// cancels the job.
func OutOfAttemptsChoice(yes bool, words string) string {
	w := strings.ToLower(strings.TrimSpace(words))
	switch {
	case w == ChoiceAccept || w == ChoiceAcceptManager:
		return ChoiceAccept
	case w == ChoiceTryOnceMore || strings.HasPrefix(w, ChoiceTryOnceMore+":") || w == "yes" || (yes && (w == "" || w == "yes")):
		return ChoiceTryOnceMore
	case w == ChoiceSendBack || strings.HasPrefix(w, ChoiceSendBack+":"):
		return ChoiceSendBack
	default:
		return ChoiceCancel
	}
}

// RoundNote is what an answer that gives a step another round says to that
// round: the text after try_once_more:, or the words themselves when they are
// no token. The bare word and a plain yes say nothing.
func RoundNote(words string) string {
	w := strings.TrimSpace(words)
	low := strings.ToLower(w)
	switch {
	case low == ChoiceTryOnceMore || low == "yes":
		return ""
	case strings.HasPrefix(low, ChoiceTryOnceMore+":"):
		return strings.TrimSpace(w[len(ChoiceTryOnceMore)+1:])
	}
	return w
}

// SendBackReason is the text after send_back:, or the words themselves when
// they are already only the reason.
func SendBackReason(words string) string {
	w := strings.TrimSpace(words)
	low := strings.ToLower(w)
	if strings.HasPrefix(low, ChoiceSendBack) {
		if i := strings.Index(w, ":"); i >= 0 {
			return strings.TrimSpace(w[i+1:])
		}
		return ""
	}
	return w
}

// NeedsKind is the wire kind for a job that is waiting, or "" when it is not.
// A publish that failed stays landed, and that kind wins over proof approval
// so the same commit is not approved twice.
func NeedsKind(it Item) string {
	if JobState(it) != "needs_you" {
		return ""
	}
	if it.PublishError != "" || (it.PublishStatus != nil && it.PublishStatus.State == "failed") {
		return NeedsPublishFailed
	}
	switch {
	case it.Failure != nil:
		if it.Failure.Code == CodeMachineLost {
			return NeedsRunnerOffline
		}
		return NeedsFailed
	case it.Stall != nil && it.Stall.GaveUp:
		if it.Stall.Kind == StallRunner || it.Stall.Kind == StallUnheld {
			return NeedsRunnerOffline
		}
		return NeedsQuestion
	case FollowUpUpdateWaiting(it):
		return NeedsApproveProof
	case it.PullRequest != nil && it.PullRequest.Conflict:
		return NeedsConflict
	case it.PullRequest != nil && it.PullRequest.ReviewDecision == "changes_requested":
		return NeedsChangesRequested
	case it.QKind == QKindAskFirst:
		return NeedsApproveStart
	case it.State == StateLanded:
		return NeedsApproveProof
	case it.QKind == NeedsRunnerOffline:
		return NeedsRunnerOffline
	case it.QKind == QKindApprove:
		// A MANUAL HOLD BETWEEN STEPS IS NOT A PLAN. Reading it as one put
		// "Plan ready" over "RunVetAndTest is next" in Needs you.
		if _, ok := StepHold(it); ok {
			return NeedsApproveStep
		}
		return NeedsApprovePlan
	case it.QKind == "cap" || it.QKind == QKindSpendCap:
		return NeedsSpendingLimit
	case it.QKind == QKindOutOfAttempts:
		return NeedsOutOfAttempts
	case it.Question != "" || it.Asking != nil:
		return NeedsQuestion
	default:
		return ""
	}
}

// QuestionKind is the needs-you kind of the job's open question: the job's
// [NeedsKind], except where the pull request's own wait outranks a step's open
// question for the kind (a conflict, changes requested). The kind stays the
// pull request's, since the queue groups by it, but the question still stands
// and is the only door that moves the step: its words, its options (Send back
// among them) and the step it sends back to. Job 31 (2026-11-17) was kind
// conflict while Follow PR waited on "followpr is not proven after 3 rounds
// · try again, send it back, or stop the job?", and needs_you carried no
// question. Where nothing outranks a question it is the job's [NeedsKind].
func QuestionKind(it Item) string {
	kind := NeedsKind(it)
	if (kind != NeedsConflict && kind != NeedsChangesRequested) || it.PullRequest == nil {
		return kind
	}
	bare := it
	pr := *it.PullRequest
	pr.Conflict, pr.ReviewDecision = false, ""
	bare.PullRequest = &pr
	switch k := NeedsKind(bare); k {
	case NeedsQuestion, NeedsOutOfAttempts, NeedsRunnerOffline:
		return k
	}
	return kind
}

// publishFailed is a landed publish the person can retry. Either the first
// line on the job or publishing.state failed is enough; both name the same wait.
func publishFailed(it Item) bool {
	if it.State != StateLanded && it.State != StateNeedsYou {
		return false
	}
	if it.PublishError != "" {
		return true
	}
	return it.PublishStatus != nil && it.PublishStatus.State == "failed"
}

// JobPersonOnly is true for every needs-you kind except a free question.
// A free question is anyone who can see the repository.
func JobPersonOnly(kind string) bool {
	switch kind {
	case NeedsApproveStart, NeedsApprovePlan, NeedsApproveStep, NeedsApproveProof, NeedsSpendingLimit, NeedsOutOfAttempts, NeedsPublishFailed, NeedsRunnerOffline, NeedsFailed, NeedsChangesRequested, NeedsConflict:
		return true
	default:
		return false
	}
}

// WhoCanAnswer is the wire's who_can_answer for a needs-you kind.
func WhoCanAnswer(kind string) string {
	if JobPersonOnly(kind) {
		return WhoJobPerson
	}
	if kind == NeedsQuestion {
		return WhoAnyoneWithRepo
	}
	return ""
}

// QuestionForm is the question object for a free question or an
// out-of-attempts ask. Other needs-you kinds have no question object.
func QuestionForm(it Item) (kind string, options []string, who string) {
	if it.QKind == QKindSpendStopped || it.QKind == QKindSpendCap || it.QKind == QKindGitHubAccess {
		return AskYesNo, []string{"yes", "no"}, WhoJobPerson
	}
	switch QuestionKind(it) {
	case NeedsRunnerOffline:
		return AskOptions, []string{ChoiceTryOnceMore, ChoiceCancel}, WhoJobPerson
	case NeedsOutOfAttempts:
		return AskOptions, OutOfAttemptChoices(it), WhoJobPerson
	case NeedsQuestion:
		who = WhoAnyoneWithRepo
		// Under a pull request's own wait (a conflict, changes requested) the
		// answer door takes only the job's person (serve's mayAnswer reads
		// [JobPersonOnly] of [NeedsKind]), so the question says so.
		if NeedsKind(it) != NeedsQuestion || FollowDecision(it) {
			who = WhoJobPerson
		}
		var opts []string
		// A STEP'S QUESTION IS KIND STEP, WITH ITS OPTIONS AS ITS ANSWERS,
		// however many there are and whatever they say: the answer door and
		// every desk read it by that kind. It went out as "options" (or
		// "yes_no", or "text") and its buttons were never drawn.
		if it.QKind == QKindStep {
			if it.Asking != nil {
				opts = append(opts, it.Asking.Options...)
			}
			return QKindStep, opts, who
		}
		if it.Asking != nil {
			opts = it.Asking.Options
		}
		if len(opts) > 0 {
			if yesNoOptions(opts) {
				return AskYesNo, append([]string(nil), opts...), who
			}
			return AskOptions, append([]string(nil), opts...), who
		}
		if it.QKind == QKindAskFirst {
			return AskYesNo, []string{"yes", "no"}, who
		}
		return QuestionText, nil, who
	default:
		return "", nil, ""
	}
}

func yesNoOptions(options []string) bool {
	if len(options) != 2 {
		return false
	}
	a := strings.ToLower(strings.TrimSpace(options[0]))
	b := strings.ToLower(strings.TrimSpace(options[1]))
	return (a == "yes" && b == "no") || (a == "no" && b == "yes")
}

// NeedsSince is when this wait started: the failure's clock, a failed
// publish's, the landed stream's end, the ask's clock, the current step's
// clock, then when the store saw the wait begin ([Item.NeedsAt]), then the
// job's own stamps.
//
// A WAIT WITH NO CLOCK OF ITS OWN WAITS FROM WHEN IT BEGAN, NOT FROM THE LAST
// WRITE. It read Changed, which every stamped write moves: a rename, a
// priority, a budget or a note on a start held for approval, a take-over, an
// AgentField run's approval or a Stop undone each recorded another needs_you
// outcome the desktop app took for a new wait, and moved factory.job's
// needs_you.since with it.
//
// A FAILED PUBLISH WAITS FROM THE MOMENT IT FAILED, whatever state the job's
// copy is in. On a Factory service the runner's report of the failure arrives
// while the copy still runs the publish, and the runner's done lands the job
// after it: read by the state, one refusal waited first from the current
// step's clock and then from the landed run's end, two waits recorded for one
// refusal, and a publish retried and refused again waited from the run's end
// as the first refusal had.
func NeedsSince(it Item) time.Time {
	if it.Failure != nil && !it.Failure.At.IsZero() {
		return it.Failure.At
	}
	if p := it.PublishStatus; p != nil && p.State == "failed" && !p.At.IsZero() {
		return p.At
	}
	if it.State == StateLanded && it.Stream != nil && !it.Stream.Ended.IsZero() {
		return it.Stream.Ended
	}
	if it.Asking != nil && !it.Asking.At.IsZero() {
		return it.Asking.At
	}
	if it.Stream != nil && it.Stream.Cur >= 0 && it.Stream.Cur < len(it.Stream.Phases) && !it.Stream.Phases[it.Stream.Cur].At.IsZero() {
		return it.Stream.Phases[it.Stream.Cur].At
	}
	if !it.NeedsAt.IsZero() {
		return it.NeedsAt
	}
	if !it.Changed.IsZero() {
		return it.Changed
	}
	return it.Created
}

// NoteWait keeps [Item.NeedsAt] across one write of the job, from before to
// it: a wait this write began is stamped now, a wait that goes on keeps its
// clock, and a job that waits on nobody has none. A wait goes on while the job
// reads needs_you with the same need, question kind and question; anything
// else is a new wait. Every store write calls it, so no road that puts a job
// in front of a person has to remember a clock.
func NoteWait(before Item, it *Item, now time.Time) {
	switch {
	case JobState(*it) != "needs_you":
		it.NeedsAt = time.Time{}
	case JobState(before) != "needs_you" || NeedsKind(before) != NeedsKind(*it) || before.QKind != it.QKind || before.Question != it.Question:
		it.NeedsAt = now
	case !before.NeedsAt.IsZero():
		it.NeedsAt = before.NeedsAt
	default:
		// A wait written before this clock was kept goes on from the clock
		// it showed, so its next write records no second wait.
		it.NeedsAt = NeedsSince(before)
	}
}

// GitHubIssue is a job that started from a GitHub issue. A number alone is
// not enough: work typed on the floor can carry a number and still have no
// issue page.
func GitHubIssue(it Item) bool {
	return it.Kind == KindIssue && it.Num > 0 && strings.TrimSpace(it.URL) != "" && it.Origin == OriginForge
}

// AskText is the person's words for the pull request body: the stored ask,
// or the issue body when the job came from GitHub.
func AskText(it Item) string {
	if it.Ask != nil {
		if text := strings.TrimSpace(it.Ask.Text); text != "" {
			return text
		}
	}
	if GitHubIssue(it) {
		return strings.TrimSpace(it.Body)
	}
	return ""
}

// ClassifyFailure reads a step error. A lost machine is not this function:
// the lease writes that code when a hold expires.
func ClassifyFailure(msg string) (code, detail string) {
	detail = firstLine(msg)
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "panic") || strings.Contains(low, "crash"):
		code = CodeCrash
	case strings.Contains(low, "provider") || strings.Contains(low, "rate limit"):
		code = CodeProviderError
	case ConnectionFailure(msg):
		code = CodeTransportError
	default:
		code = CodeToolError
	}
	return code, detail
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

// RoundSummary is the one line a finished round leaves on the step, which is
// what the Timeline shows of it: `reported for the step · …` when the factory
// made the report ([StageResult.Inferred]), and `… · updated 2 times` when the
// step reported again after its first report, so a person can see that the
// step corrected itself and that what they read is its last word.
func RoundSummary(res StageResult) string {
	line := roundWords(res)
	switch {
	case res.Inferred:
		return ReportedForTheStep + " · " + line
	case res.Reports == 2:
		return line + " · updated 1 time"
	case res.Reports > 2:
		return line + " · updated " + strconv.Itoa(res.Reports-1) + " times"
	}
	return line
}

// ReportedForTheStep is how a report the factory made for a step is marked
// wherever a person reads it.
const ReportedForTheStep = "reported for the step"

// roundWords is what a round said, in one line.
func roundWords(res StageResult) string {
	if line := firstLine(res.Output); line != "" {
		return line
	}
	switch {
	case res.Findings == 1:
		return "1 finding"
	case res.Findings > 1:
		return strconv.Itoa(res.Findings) + " findings"
	case res.Exit != 0:
		return "exit " + strconv.Itoa(res.Exit)
	case res.Done:
		return "done"
	default:
		return "no result"
	}
}

// RoundCap is how many round lines a step may keep: its max, or the round
// it has been allowed to reach when that is higher, and never more than
// RoundLinesMost.
func RoundCap(max, round int) int {
	if max < 1 {
		max = 1
	}
	if round > max {
		max = round
	}
	if max > RoundLinesMost {
		return RoundLinesMost
	}
	return max
}

// NoteRound records one finished try. Re-delivery of the same conversation
// updates that try; a new conversation never erases an earlier one just because
// recovery reused its round number. Legacy checks without chats use the round.
func NoteRound(ph *Phase, cap int, line RoundLine) {
	if ph == nil || line.Round < 1 {
		return
	}
	if cap < 1 {
		cap = 1
	}
	replaced := false
	for i := range ph.Rounds {
		if (line.Chat != "" && ph.Rounds[i].Chat == line.Chat) || (line.Chat == "" && ph.Rounds[i].Chat == "" && ph.Rounds[i].Round == line.Round) {
			// A LINE THAT DOES NOT SAY HOW THE TRY ENDED KEEPS WHAT WAS SAID: a
			// worker's report and a rerun's note carry the try again without
			// its word, which the factory judged from the report it folded.
			// A line that says the try was rejected never keeps a word that said
			// it passed, so only a line that agrees with the old one keeps it.
			if old := ph.Rounds[i]; line.Result == "" && old.Round == line.Round && old.Rejected == line.Rejected {
				line.Result, line.Reason = old.Result, old.Reason
			}
			// Who sent the try back is kept the same way: a later copy of the
			// line that does not say it does not unsay it.
			if old := ph.Rounds[i]; line.SentBackBy == "" && old.Round == line.Round {
				line.SentBackBy = old.SentBackBy
			}
			// And so are the try's test counts.
			if old := ph.Rounds[i]; line.Tests == nil && old.Round == line.Round {
				line.Tests = old.Tests
			}
			if old := ph.Rounds[i]; line.Cases == nil && old.Round == line.Round {
				line.Cases = old.Cases
			}
			ph.Rounds[i] = line
			replaced = true
			break
		}
	}
	if !replaced {
		ph.Rounds = append(ph.Rounds, line)
	}
	if len(ph.Rounds) > cap {
		ph.Rounds = append([]RoundLine(nil), ph.Rounds[len(ph.Rounds)-cap:]...)
	}
}

// NewFailure is the failure a step just had. attempts is at least 1.
func NewFailure(step, code, detail, machine, next string, attempts int, at time.Time) Failure {
	if attempts < 1 {
		attempts = 1
	}
	return Failure{Step: step, Code: code, Detail: detail, Attempts: attempts, Machine: machine, Next: next, At: at}
}

// StampFailure writes the failure on the job and on the named step, when
// that step is in the run. The step's state is left as it was: a requeued
// step is still the one a worker continues, and marking it failed would
// skip it.
// RefusedLine opens the failure line a worker logs when it gives a job back
// without running it ("this machine could not run it: <why>"). The line is
// reported on its own just before the job is returned, so it is that return's
// explanation.
const RefusedLine = "this machine could not run it: "

// LineExplainsReturn reports whether line, the last of a job's log, already
// says why the job went back to Backlog: it is the worker's refusal
// ([RefusedLine]) or it says the job's recorded failure. Any other line, a
// failure left from an earlier step included, explains nothing about the
// return, so the return still gets its own words.
func LineExplainsReturn(it Item, line LogLine) bool {
	text := strings.TrimSpace(line.Text)
	if text == "" {
		return false
	}
	if line.Tone == "fail" && strings.HasPrefix(text, RefusedLine) {
		return true
	}
	if it.Failure == nil {
		return false
	}
	detail := strings.TrimSpace(it.Failure.Detail)
	first, _, _ := strings.Cut(detail, "\n")
	return detail != "" && (strings.Contains(text, strings.TrimSpace(first)) || strings.Contains(detail, text))
}

func StampFailure(it *Item, f Failure) {
	if it == nil {
		return
	}
	cp := f
	it.Failure = &cp
	if it.Stream == nil {
		return
	}
	for i := range it.Stream.Phases {
		if it.Stream.Phases[i].Name != f.Step {
			continue
		}
		step := f
		it.Stream.Phases[i].Failure = &step
		return
	}
}

// MayAct is the who-may-act table for one caller. caller is a forge handle.
func MayAct(it Item, caller string) Acts {
	caller = NormalizeHandle(caller)
	person := it.Person()
	owner := person == "" || caller == person
	if StoppedByPerson(it) {
		return Acts{RunAgain: owner, CancelJob: owner, Reply: true}
	}
	var answer bool
	// The open question decides who answers, also where a pull request's wait
	// outranks it for the kind ([QuestionKind]); under that wait only the
	// job's person answers, as the answer door does.
	asked := QuestionKind(it)
	switch asked {
	case NeedsQuestion:
		answer = asked == NeedsKind(it) || owner
		if FollowDecision(it) {
			answer = owner && FollowInstructionBlock(it) == ""
		}
	case NeedsApproveStart, NeedsApprovePlan, NeedsApproveStep, NeedsApproveProof, NeedsSpendingLimit, NeedsOutOfAttempts, NeedsRunnerOffline:
		answer = owner
	}
	if it.QKind == QKindSpendStopped {
		answer = owner
	}
	assign := person == ""
	return Acts{
		Approve: owner, RunAgain: owner, CancelJob: owner, RetryPublish: owner,
		Answer: answer, AssignToMe: assign, Reply: true,
	}
}
