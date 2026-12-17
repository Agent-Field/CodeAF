package factory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ChoiceAccept is the person's fourth answer to a step that stopped short:
// the step counts as finished as it stands, and the run goes on.
const ChoiceAccept = "accept"

// ChoiceAcceptManager is the same answer given by the job's main agent
// (serve's manager decision). It finishes the step as accept does, and its
// record says the manager took it ([AcceptedByManager]).
const ChoiceAcceptManager = "accept as manager"

// Who took a step as it stands ([StepAcceptance.By]). The owner's and Auto's
// acceptances bind later checks, claims and findings. A manager's decision
// is recorded separately. Older records without an actor confer no acceptance.
const (
	AcceptedByOwner   = "owner"
	AcceptedByManager = "manager"
	// AcceptedByAuto is Auto's own acceptance: in Auto a verifying step that
	// ends short is taken as it stands and the job goes on, its shortfall
	// listed on the pull request (the owner's decision, 2026-12-16: checks
	// advise in Auto; a repository's CI and the person's merge are the gates).
	// It binds as the owner's does, because Auto is the mode the person chose,
	// and is recorded as its own so nobody reads it as the person's word.
	AcceptedByAuto = "auto"
)

// bindingAcceptance says an acceptance by holds without a person's
// reapproval: the owner's, or Auto's.
func bindingAcceptance(by string) bool { return by == AcceptedByOwner || by == AcceptedByAuto }

// AcceptedByOf is who an accept answer's words say took the step.
func AcceptedByOf(words string) string {
	if strings.EqualFold(strings.TrimSpace(words), ChoiceAcceptManager) {
		return AcceptedByManager
	}
	return AcceptedByOwner
}

// AcceptedPrefix marks, in a step's saved notes, a shortfall the person
// accepted. THE NOTE IS THE WHOLE RECORD: a step's notes cross between the
// factory and a worker both ways and reach every later step's brief, so an
// acceptance kept anywhere else would be lost on one of those trips.
//
// IT NAMES NOBODY. The job's main agent may accept a step too, and this line
// reaches the pull request: "by the owner" over an agent's decision would be
// a public untruth. Who accepted, and why, is on the job's log and record.
const AcceptedPrefix = "Accepted as it stands:"

// acceptedPrefixOwner is how the note began before the main agent could
// accept; saved jobs carry it, and it is read as the same note.
const acceptedPrefixOwner = "Accepted by the owner:"

// CutAccepted answers what an accepted-shortfall note says after its lead,
// and whether n is such a note, in either spelling.
func CutAccepted(n string) (string, bool) {
	if rest, ok := strings.CutPrefix(n, AcceptedPrefix); ok {
		return rest, true
	}
	return strings.CutPrefix(n, acceptedPrefixOwner)
}

// unresolvedCheckPrefix is verification.FailurePrefix, which this package
// cannot import. run's tests hold the two together.
const unresolvedCheckPrefix = "Unresolved verification command failed:"

// OffersAccept says whether the person may accept the step the job waits on.
// Only a step that judges the work and reported what it found can be
// accepted: Test, Review and Proof, before anything is published, and a
// Write that left no change ([WriteUnchanged]). A step that makes the work
// otherwise, one that never reported, a check the machine could not finish,
// and everything after publish cannot.
func OffersAccept(it Item) bool {
	if StoppedByPerson(it) || it.State != StateNeedsYou || it.QKind != QKindOutOfAttempts || it.Stream == nil ||
		it.Stream.Cur < 0 || it.Stream.Cur >= len(it.Stream.Phases) || it.Stream.Phases[it.Stream.Cur].State != PhaseWaiting {
		return false
	}
	return AcceptableStep(it, it.Stream.Cur)
}

// AcceptableStep is [OffersAccept] for step i without the question: what the
// runner reads before it asks, to know whether accept is among the answers.
func AcceptableStep(it Item, i int) bool {
	if it.Stream == nil || i < 0 || i >= len(it.Stream.Phases) {
		return false
	}
	if it.PullRequest != nil || it.FollowUp != nil || it.Publishing || it.PublishStatus != nil {
		return false
	}
	ph := it.Stream.Phases[i]
	if ph.Result == nil || ph.Result.Checkpoint || ph.Result.ExecutionBlocked != "" || (ph.Verification != nil && ph.Verification.State == "incomplete") {
		return false
	}
	if ph.Kind != "" && ph.Kind != StageChat {
		return false
	}
	j := StageIndex(it.Stages, ph.Name)
	if j < 0 {
		return false
	}
	st := it.Stages[j]
	if (st.Kind != "" && st.Kind != StageChat) || IsCIRepairStage(st) {
		return false
	}
	r := ph.Result
	if strings.EqualFold(strings.TrimSpace(st.Name), "write") {
		// A WRITE THAT LEFT NO CHANGE CAN GO ON WITH NONE. Until 2026-12-16 its
		// only answers were another round, which finds the same checkout, or a
		// stop (factory-playground#1, job 36). Taken as it stands, the steps
		// after it check that nothing was needed, and a run that changed
		// nothing ends with a comment on the issue, not a pull request.
		return !r.Done && r.UnchangedWriteBase != "" && r.UnchangedWriteBase == it.ChangeBase &&
			(it.Change == nil || len(it.Change.Files) == 0)
	}
	return VerifiesWork(st) && (r.Done || r.Findings > 0 || len(r.Claims) > 0 || len(unresolvedChecks(r.Notes)) > 0)
}

// WriteUnchanged is the first line of a write round that left the checkout
// as the run found it (internal/factory/run's change.go writes it).
const WriteUnchanged = "the checkout has no change from where the run began"

// SameChecksWaiting ends the note of a step stopped because another round
// found the same checks failing on the unchanged checkout (its name opens it).
const SameChecksWaiting = " is waiting because the same checks failed on the unchanged checkout"

// RetryCannotHelp says that step i, stopped out of rounds, cannot get further
// by another round, so taking it as it stands is the answer that works: its
// Write left no change, its checks failed the same on an unchanged checkout,
// or every claim it did not show is one this environment can never show
// ([Claim.CannotShow]). Only a step that may be accepted ([AcceptableStep]).
// A surface recommends Accept for it rather than another paid round
// (playground jobs 13 and 36, 2026-12-16).
func RetryCannotHelp(it Item, i int) bool {
	if !AcceptableStep(it, i) {
		return false
	}
	ph := it.Stream.Phases[i]
	if ph.Result.UnchangedWriteBase != "" || strings.HasSuffix(strings.TrimSpace(ph.Note), SameChecksWaiting) {
		return true
	}
	unshown := 0
	for _, cl := range ph.Result.Claims {
		if cl.OK {
			continue
		}
		if strings.TrimSpace(cl.CannotShow) == "" {
			return false
		}
		unshown++
	}
	return unshown > 0
}

// VerifiesWork says a step is judged on what it leaves (until green, no new
// failures, clean or proven). A custom rule cannot turn Plan or Write into
// an advisory check.
func VerifiesWork(st Stage) bool {
	switch strings.ToLower(strings.TrimSpace(st.Name)) {
	case "plan", "write":
		return false
	}
	switch strings.TrimSpace(st.Until) {
	case UntilGreen, UntilNoNewFailures, UntilClean, UntilProven:
		return true
	}
	return false
}

// OutOfAttemptChoices are the answers this job's stuck step takes, with
// accept only where [OffersAccept] holds.
func OutOfAttemptChoices(it Item) []string {
	out := append([]string(nil), OutOfAttemptOptions...)
	if OffersAccept(it) {
		out = append(out, ChoiceAccept)
	}
	return out
}

// StepAcceptance is the accept door's record of a step taken as it stands:
// the round it was taken on, when, the exact checks accepted and why. Only
// [AcceptStep] writes one, and it holds only while the step stays done on
// that round ([acceptanceOf]).
type StepAcceptance struct {
	// By is who accepted: [AcceptedByOwner], [AcceptedByManager] or
	// [AcceptedByAuto].
	By string `json:",omitempty"`
	// Handle is the owner's handle when the acceptance was written by a
	// door that knows the caller ([ReapproveStep]).
	Handle string          `json:",omitempty"`
	Round  int             `json:",omitempty"`
	At     time.Time       `json:",omitzero"`
	Checks []AcceptedCheck `json:",omitempty"`
	Why    string          `json:",omitempty"`
	// Result is the digest of the result accepted ([acceptedResult]): a step
	// whose result is replaced is not the step accepted.
	Result string `json:",omitempty"`
	// Waived is the claims the step had not shown when it was taken as it
	// stands, word for word: a proof accepted as is waives them.
	Waived []string `json:",omitempty"`
}

// AcceptedCheck is one failing check taken as it stands: its exact command
// and the guard's own line for it, and, from the factory's receipt of it, its
// ID ([CheckCommand] of the exact command the receipt measured) and the tree
// it was measured on (Revision: head and fingerprint). A check with no receipt
// has neither, and carries nothing ([CarryAccepted]).
type AcceptedCheck struct {
	Args     []string
	Words    string
	ID       string `json:",omitempty"`
	Revision string `json:",omitempty"`
	// Cwd and Receipt are the folder the bound receipt ran in and that
	// receipt's own identity (a digest of the receipt as the factory wrote
	// it). A later step carries the check only in that folder.
	Cwd     string `json:",omitempty"`
	Receipt string `json:",omitempty"`
	// Ambiguous says more than one receipt could be the check the line
	// names; the acceptance binds none, and carries nothing.
	Ambiguous bool `json:",omitempty"`
}

// AcceptStep records the person's acceptance on the step, at now, and
// answers what was accepted. Each unresolved check the factory's guard
// recorded becomes an accepted one, word for word and by its exact command,
// so a later step's guard can tell the same failure from a new one; a
// shortfall with no failing check (open findings, a claim not shown) is kept
// as why. The record ([Phase.Accepted]) is the acceptance; the notes it
// rewrites are what a reader sees. The result's own done, exit and findings
// stay as reported.
func AcceptStep(ph *Phase, why, by string, now time.Time) []string {
	if ph.Result == nil {
		ph.Result = &StageResult{}
	}
	rec := &StepAcceptance{By: by, Round: ph.Round, At: now, Why: strings.TrimSpace(why)}
	receipts := checkReceipts(ph.Result.Notes)
	var accepted []string
	notes := make([]string, 0, len(ph.Result.Notes)+1)
	for _, n := range ph.Result.Notes {
		if rest, ok := strings.CutPrefix(n, unresolvedCheckPrefix); ok {
			rest = strings.TrimSpace(rest)
			accepted = append(accepted, rest)
			rec.Checks = append(rec.Checks, acceptedCheck(rest, receipts))
			n = AcceptedPrefix + " " + rest
		}
		notes = append(notes, n)
	}
	if len(accepted) == 0 {
		if rec.Why == "" {
			rec.Why = ph.Name + " as it stands"
		}
		accepted = append(accepted, rec.Why)
		notes = append(notes, AcceptedPrefix+" "+rec.Why)
	}
	ph.Result.Notes = notes
	rec.Result = acceptedResult(ph.Result)
	for _, cl := range ph.Result.Claims {
		if !ClaimShown(cl) && cl.Medium != "policy" && cl.Medium != MediumAccepted {
			rec.Waived = append(rec.Waived, cl.Text)
		}
	}
	ph.Accepted = rec
	return accepted
}

// acceptedCheck is the guard's line words bound to the ONE receipt of the
// check it names: the line names a program by its file name and the folder
// it ran in; the receipt holds the exact command, the folder and the tree.
// Exactly one failing receipt in that folder must match: none binds nothing,
// and more than one is ambiguous and binds nothing either. What is kept is
// that receipt's identity: full arguments, folder, receipt and tree.
func acceptedCheck(words string, receipts []checkReceipt) AcceptedCheck {
	args := checkArgs(words)
	cwd, named := checkCwd(words)
	out := AcceptedCheck{Args: args, Words: words}
	if len(args) == 0 || !named {
		return out
	}
	var match []checkReceipt
	for _, r := range receipts {
		if r.Outcome != "passed" && r.Cwd == cwd && (slices.Equal(args, r.Check) || slices.Equal(args, portableArgs(r.Check))) {
			match = append(match, r)
		}
	}
	switch {
	case len(match) > 1:
		out.Ambiguous = true
	case len(match) == 1:
		r := match[0]
		out.Args, out.ID, out.Revision = slices.Clone(r.Check), CheckCommand(r.Check), r.After.text()
		out.Cwd, out.Receipt = r.Cwd, r.id
	}
	return out
}

// checkCwd is the folder a guard's line says its check ran in: the
// " (in …)" after the quoted arguments.
func checkCwd(words string) (string, bool) {
	rest := words
	for strings.HasPrefix(rest, "'") {
		end := strings.IndexByte(rest[1:], '\'')
		if end < 0 {
			return "", false
		}
		rest = rest[end+2:]
		if after, ok := strings.CutPrefix(rest, "\\'"); ok {
			rest = after
			continue
		}
		rest = strings.TrimPrefix(rest, " ")
	}
	in, ok := strings.CutPrefix(rest, "(in ")
	if !ok {
		return "", false
	}
	cwd, _, ok := strings.Cut(in, ")")
	return cwd, ok
}

// bindingAcceptanceOf is the step's acceptance while it holds and only when
// it binds: the owner took it ([AcceptedByOwner]), or Auto did
// ([AcceptedByAuto]).
func bindingAcceptanceOf(ph Phase) *StepAcceptance {
	if a := acceptanceOf(ph); a != nil && bindingAcceptance(a.By) {
		return a
	}
	return nil
}

// KeepAcceptance keeps rec, the acceptance written where the answer arrived,
// on a phase a worker's report has just moved: still running on the round it
// was accepted on, or done on it with the result that was accepted, ended
// when the report finished it. Any other phase has none. A report never
// writes an acceptance of its own.
func KeepAcceptance(ph *Phase, rec *StepAcceptance) {
	ph.Accepted = nil
	if rec == nil || rec.Round != ph.Round {
		return
	}
	switch ph.State {
	case PhaseRunning, PhaseWaiting:
		ph.Accepted = rec
	case PhaseDone:
		if rec.Result != acceptedResult(ph.Result) {
			return
		}
		kept := *rec
		kept.At = ph.At
		ph.Accepted = &kept
	}
}

// acceptanceOf is the step's acceptance while it holds: the step is done on
// the round it was accepted on and ended when it was accepted. A step sent
// back, run again or reopened has none.
func acceptanceOf(ph Phase) *StepAcceptance {
	a := ph.Accepted
	if a == nil || ph.State != PhaseDone || a.Round != ph.Round || !a.At.Equal(ph.At) || a.Result != acceptedResult(ph.Result) {
		return nil
	}
	return a
}

// acceptedResult is a digest of what a step reported, its notes left out
// (accepting rewrites them), so an acceptance holds only for that report.
func acceptedResult(r *StageResult) string {
	if r == nil {
		return ""
	}
	raw, _ := json.Marshal(struct {
		Done               bool
		Exit               int
		Findings           int
		Claims             []Claim
		Output             string
		UnchangedWriteBase string `json:",omitempty"`
	}{r.Done, r.Exit, r.Findings, r.Claims, r.Output, r.UnchangedWriteBase})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// checkArgs is the exact command a guard's line names (`'go' 'test' './...'
// (in …) · failed` is go, test, ./...), read as the shell quoting it was
// written in, or nil when the line names no command.
func checkArgs(words string) []string {
	var args []string
	rest := words
	for strings.HasPrefix(rest, "'") {
		var arg strings.Builder
		for strings.HasPrefix(rest, "'") {
			end := strings.IndexByte(rest[1:], '\'')
			if end < 0 {
				return nil
			}
			arg.WriteString(rest[1 : end+1])
			rest = rest[end+2:]
			if after, ok := strings.CutPrefix(rest, "\\'"); ok {
				arg.WriteByte('\'')
				rest = after
				continue
			}
			break
		}
		args = append(args, arg.String())
		rest = strings.TrimPrefix(rest, " ")
	}
	return args
}

// StuckReason is a stuck step's question without the choices it ends on:
// `test is not green after 2 rounds: … · try again, or stop the job?` is
// `test is not green after 2 rounds: …`.
func StuckReason(question string) string {
	q := strings.TrimSpace(question)
	if strings.HasSuffix(q, "?") {
		if cut := strings.LastIndex(q, " · "); cut > 0 {
			return strings.TrimSpace(q[:cut])
		}
	}
	return q
}

// AcceptedStep names a finished step, who accepted it and what fell short.
type AcceptedStep struct {
	Step string
	By   string
	What []string
}

// AcceptedSteps lists every binding acceptance that holds on the job's
// finished steps ([bindingAcceptanceOf]), in step order: each check accepted, word for word,
// or why when none was. A note saying a step was accepted is not one.
func AcceptedSteps(it Item) []AcceptedStep {
	if it.Stream == nil {
		return nil
	}
	var out []AcceptedStep
	for _, ph := range it.Stream.Phases {
		a := bindingAcceptanceOf(ph)
		if a == nil {
			continue
		}
		var what []string
		for _, c := range a.Checks {
			what = append(what, c.Words)
		}
		if len(what) == 0 && a.Why != "" {
			what = append(what, a.Why)
		}
		if len(what) > 0 {
			out = append(out, AcceptedStep{Step: ph.Name, By: a.By, What: what})
		}
	}
	return out
}

// AcceptedFailures is every accepted shortfall as one list: what a later
// step's verification guard does not count against it.
func AcceptedFailures(it Item) []string {
	var out []string
	for _, s := range AcceptedSteps(it) {
		out = append(out, s.What...)
	}
	return out
}

func unresolvedChecks(notes []string) []string {
	var out []string
	for _, n := range notes {
		if rest, ok := strings.CutPrefix(n, unresolvedCheckPrefix); ok {
			out = append(out, strings.TrimSpace(rest))
		}
	}
	return out
}

// ── AN ACCEPTANCE THAT IS NOT THE OWNER'S WAITS FOR THE OWNER ──────────────
//
// The owner's and Auto's acceptances bind ([bindingAcceptanceOf]). Two others
// reach a landed job: the main agent's, which let the run go on, and one
// kept before the record named who accepted (in a step's note only, or in a
// record that names nobody), which nothing can tell from the main agent's.
// Failing closed alone left such a job reading "a claim not shown" with no
// door but sending the work back. The job names those steps instead, and the
// owner may take each as it stands themselves ([ReapproveStep]).

// NeedsReapproval lists, in step order, the finished steps of a landed job
// that hold a legacy acceptance or a manager acceptance outside a proof
// step. Explicit manager acceptance on a proof step is already binding.
func NeedsReapproval(it Item) []string {
	if it.Stream == nil || it.State != StateLanded {
		return nil
	}
	var out []string
	for i, ph := range it.Stream.Phases {
		if legacyAcceptance(it, i) {
			out = append(out, ph.Name)
		}
	}
	return out
}

// LegacyAccepted says the step's acceptance was kept before codeaf recorded
// who accepted: a record without By, or no record and a note saying so.
func LegacyAccepted(ph Phase) bool {
	if ph.Accepted != nil {
		return ph.Accepted.By == ""
	}
	return ph.Result != nil && len(acceptedNotes(ph.Result.Notes)) > 0
}

// legacyAcceptance says step i is finished, could be accepted, and holds an
// acceptance that requires a person to reapprove: a legacy record or note,
// or a manager acceptance outside a proof step. An invalidated record does
// not count.
func legacyAcceptance(it Item, i int) bool {
	ph := it.Stream.Phases[i]
	if ph.State != PhaseDone || !AcceptableStep(it, i) {
		return false
	}
	if ph.Accepted != nil {
		a := acceptanceOf(ph)
		return a != nil && !bindingAcceptance(a.By) && !(a.By == AcceptedByManager && acceptsUnshownProof(it, ph))
	}
	return len(acceptedNotes(ph.Result.Notes)) > 0
}

// acceptedNotes is what each accepted-shortfall note says after its lead.
func acceptedNotes(notes []string) []string {
	var out []string
	for _, n := range notes {
		if rest, ok := CutAccepted(n); ok {
			out = append(out, strings.TrimSpace(rest))
		}
	}
	return out
}

// ErrNoReapproval refuses a re-approval for a step that does not need one.
var ErrNoReapproval = errors.New("that step does not wait for its acceptance to be approved again")

// ErrReapprovalNotOwner refuses a re-approval by anyone but the job's
// recorded person: the record it writes says the owner accepted.
var ErrReapprovalNotOwner = errors.New("only the job's recorded owner can approve an acceptance again")

// ReapproveStep is the owner taking as it stands, on the record, a step the
// job landed with an acceptance that is not theirs ([NeedsReapproval]). It
// writes the owner's record on the step as it stands: the result it
// reported, its round and end, the checks the earlier acceptance named,
// bound to their receipts, and its reason. The notes stay as they are.
//
// THE WRITE ITSELF NAMES THE OWNER: who is the caller, and it must be the
// job's recorded person ([Item.Person]); a job with no person has no owner to
// write. The job must have landed. The record keeps who.
func ReapproveStep(it *Item, step, who string) error {
	if it.Stream == nil || it.State != StateLanded {
		return ErrNoReapproval
	}
	who = NormalizeHandle(who)
	if who == "" || it.Person() == "" || who != it.Person() {
		return ErrReapprovalNotOwner
	}
	i := slices.IndexFunc(it.Stream.Phases, func(ph Phase) bool { return ph.Name == step })
	if i < 0 || !legacyAcceptance(*it, i) {
		return ErrNoReapproval
	}
	ph := &it.Stream.Phases[i]
	rec := &StepAcceptance{By: AcceptedByOwner, Handle: who, Round: ph.Round, At: ph.At, Result: acceptedResult(ph.Result)}
	receipts := checkReceipts(ph.Result.Notes)
	var whys []string
	if old := ph.Accepted; old != nil {
		whys = append(whys, old.Why)
		for _, c := range old.Checks {
			rec.Checks = append(rec.Checks, acceptedCheck(c.Words, receipts))
		}
	} else {
		for _, rest := range acceptedNotes(ph.Result.Notes) {
			if strings.HasSuffix(rest, " · failed") {
				rec.Checks = append(rec.Checks, acceptedCheck(rest, receipts))
			} else {
				whys = append(whys, rest)
			}
		}
	}
	whys = slices.DeleteFunc(whys, func(w string) bool { return strings.TrimSpace(w) == "" })
	rec.Why = strings.Join(whys, "; ")
	if rec.Why == "" && len(rec.Checks) == 0 {
		rec.Why = ph.Name + " as it stands"
	}
	ph.Accepted = rec
	return nil
}

// ── A CLAIM AN ACCEPTED STEP DID NOT SHOW NO LONGER BLOCKS ──────────────────
//
// Proof with a claim not shown is a step that can be taken as it stands
// ([OffersAccept]): the person says so on its card, or the job's main agent
// does with its reason. Until this rule that acceptance finished the step and
// nothing more. The claim stayed on the job's sheet as a failing finding, so
// the job landed reading "Checked and ready to publish", offered Approve, and
// the approval's own gate refused it ("has a claim not shown"). In Manual
// nothing the job offered moved it; in Auto it ran three repairs of a finding
// already accepted and then paused.
//
// An accepted step's unshown claim is accepted with it. It stays on the sheet
// and on the step's result, with what was accepted and why, for the approval
// and the pull request to show; it only stops counting as a finding that
// still stands ([FindingStands]).

// FindingAccepted says a failing proof row was taken as it stands: every step
// whose latest round reports the claim as not shown is finished with an
// acceptance on its result ([AcceptStep]). A step sent back to run again has
// a new result and no acceptance, so its claim stands again. A repository
// policy row is never accepted this way: the repository's own rules stay
// hard.
func FindingAccepted(it Item, kind string, cl Claim) bool {
	return findingAcceptedBy(it, kind, cl) != ""
}

// findingAcceptedBy names the least privileged acceptance covering the claim.
// The proof gate and publication use the same record, so a manager's decision
// can never appear as the person's.
func findingAcceptedBy(it Item, kind string, cl Claim) string {
	if cl.OK || kind != OverrideProof || cl.Medium == "policy" || it.Stream == nil {
		return ""
	}
	if cl.Medium == MediumAccepted {
		if a := carriedAcceptance(it, cl); a != nil {
			return a.By
		}
		return ""
	}
	// THE LATEST STEP THAT REPORTS THE CLAIM NOT SHOWN IS ITS VERDICT. Write
	// restating the brief's "keeps 60 fps" unshown before Proof ran is not a
	// finding of its own once Proof has judged the same claim and been taken
	// as it stands (t-dqld: the earlier report made every accepted proof read
	// as a standing finding, and Auto ran Prove, Prove2, Prove3 on it). A step
	// after the accepted one that reports it failing again, or the accepted
	// step run again, is the verdict instead, and the claim stands.
	key := ClaimKey(cl.Text)
	last := -1
	for i, ph := range it.Stream.Phases {
		if ph.Result == nil {
			continue
		}
		if slices.ContainsFunc(ph.Result.Claims, func(reported Claim) bool {
			return !reported.OK && reported.Medium != "policy" && ClaimKey(reported.Text) == key
		}) {
			last = i
		}
	}
	if last < 0 {
		return ""
	}
	ph := it.Stream.Phases[last]
	a := acceptanceOf(ph)
	if a == nil || (!bindingAcceptance(a.By) && !(a.By == AcceptedByManager && acceptsUnshownProof(it, ph))) {
		return ""
	}
	return a.By
}

func acceptsUnshownProof(it Item, ph Phase) bool {
	i := StageIndex(it.Stages, ph.Name)
	return i >= 0 && it.Stages[i].Until == UntilProven && ph.Result != nil &&
		slices.ContainsFunc(ph.Result.Claims, func(cl Claim) bool {
			return !cl.OK && cl.Medium != "policy" && cl.Medium != MediumAccepted
		})
}

// ── AN ACCEPTED FAILURE IS CARRIED INTO LATER STEPS AS ACCEPTED ────
//
// Test accepted as it stands with a required check failing on base too, and
// Proof restated that failure as a failing claim, filed as a repository
// policy row, which no acceptance reaches: Proof could never pass (live round
// 6). A failing claim that restates a check accepted on an earlier step is
// covered by that acceptance.

// MediumAccepted marks a claim the factory carried as accepted
// ([CarryAccepted]). Only the factory sets it: a step's report that names it
// is read as an ordinary claim.
const MediumAccepted = "accepted"

// CarriedAcceptance is where a claim carried as accepted was accepted: the
// earlier step and round that were accepted, the exact check, and the tree it
// was measured on. Only [CarryAccepted] writes one; [CarriedHolds] checks it
// against the job's own record wherever the claim is read.
type CarriedAcceptance struct {
	Step     string `json:",omitempty"`
	Round    int    `json:",omitempty"`
	Check    string `json:",omitempty"`
	Revision string `json:",omitempty"`
	// By and ByRound are the later step, and its round, whose own stored
	// receipt measured the check failing again on Revision: the carry holds
	// only while that receipt is in that step's notes ([CarriedHolds]).
	By      string `json:",omitempty"`
	ByRound int    `json:",omitempty"`
}

// CarryAccepted is step i's claims with each failing one tied to a check the
// owner or Auto accepted carried as accepted: medium [MediumAccepted], with evidence
// saying where it was accepted and [Claim.Carried] saying exactly what. A
// claim is tied by its [Claim.Check] alone, never its text, and only when:
//
//   - this step's own factory receipt measured that exact command failing as
//     an accepted one, on a tree;
//   - an EARLIER step holds a binding acceptance ([bindingAcceptanceOf]) of
//     that same exact command, bound to one receipt ([acceptedCheck]) and
//     measured in that same folder on that same tree.
//
// A program named by another path is another command, and a check measured
// on another tree is another failure. A policy row is never carried: the
// repository's rules stay hard. Every other claim is as it was.
func CarryAccepted(it Item, i int, res StageResult) []Claim {
	type held struct {
		step  string
		round int
		AcceptedCheck
	}
	var checks []held
	if it.Stream != nil {
		for j, ph := range it.Stream.Phases {
			if j >= i {
				break
			}
			if a := bindingAcceptanceOf(ph); a != nil {
				for _, c := range a.Checks {
					if c.ID != "" && c.Revision != "" && c.Receipt != "" && !c.Ambiguous {
						checks = append(checks, held{ph.Name, a.Round, c})
					}
				}
			}
		}
	}
	out := append([]Claim(nil), res.Claims...)
	for k := range out {
		out[k].Carried = CarriedAcceptance{}
		if out[k].Medium == MediumAccepted {
			out[k].Medium = ""
		}
	}
	if len(checks) == 0 {
		return out
	}
	measured := checkReceipts(res.Notes)
	for k, cl := range out {
		if cl.OK || cl.Medium == "policy" || cl.Check == "" {
			continue
		}
		for _, r := range measured {
			if !r.Accepted || r.Outcome == "passed" || CheckCommand(r.Check) != cl.Check || r.Before.text() == "" {
				continue
			}
			for _, c := range checks {
				if c.ID == cl.Check && c.Revision == r.Before.text() && c.Cwd == r.Cwd {
					out[k].Medium = MediumAccepted
					out[k].Evidence = "Accepted as it stands on " + c.step + ": " + c.Words
					out[k].Carried = CarriedAcceptance{Step: c.step, Round: c.round, Check: c.ID, Revision: c.Revision,
						By: it.Stream.Phases[i].Name, ByRound: it.Stream.Phases[i].Round}
					break
				}
			}
			break
		}
	}
	return out
}

// CarriedHolds says a claim carried as accepted is held by the job's own
// record: an earlier step of that name holds a binding acceptance on that
// round, of that exact check measured on that tree, and the later step the
// carry names (By, on ByRound) reported the claim with the factory's own
// receipt, in its stored notes, of that exact check failing as an accepted
// one on that same tree. THE CLAIM IS NEVER ITS OWN WITNESS: that a step
// reported it says nothing; the receipt is the evidence. A claim marked
// accepted that is not so held is a failing claim like any other.
func CarriedHolds(it Item, cl Claim) bool {
	return carriedAcceptance(it, cl) != nil
}

// A carried claim takes its actor from the original binding acceptance.
func carriedAcceptance(it Item, cl Claim) *StepAcceptance {
	c := cl.Carried
	if cl.OK || cl.Medium != MediumAccepted || it.Stream == nil || c.Step == "" || c.Check == "" || c.Revision == "" ||
		c.Check != cl.Check || c.By == "" || c.By == c.Step {
		return nil
	}
	for j, ph := range it.Stream.Phases {
		if ph.Name != c.Step {
			continue
		}
		a := bindingAcceptanceOf(ph)
		if a == nil || a.Round != c.Round {
			continue
		}
		k := slices.IndexFunc(a.Checks, func(k AcceptedCheck) bool {
			return k.ID == c.Check && k.Revision == c.Revision && k.Receipt != "" && !k.Ambiguous
		})
		if k < 0 {
			continue
		}
		cwd := a.Checks[k].Cwd
		for _, later := range it.Stream.Phases[j+1:] {
			if later.Name != c.By || later.Round != c.ByRound || later.Result == nil || !slices.ContainsFunc(later.Result.Claims, cl.Same) {
				continue
			}
			if slices.ContainsFunc(checkReceipts(later.Result.Notes), func(r checkReceipt) bool {
				return r.Accepted && r.Outcome != "passed" && CheckCommand(r.Check) == c.Check && r.Cwd == cwd && r.Before.text() == c.Revision
			}) {
				return a
			}
		}
	}
	return nil
}

// WithoutUnheldCarries is claims with every carried mark the job's record
// does not hold taken off ([CarriedHolds]): what every report path keeps of a
// step's or a worker's claims, so a mark is never taken on its own word.
func WithoutUnheldCarries(it Item, claims []Claim) []Claim {
	out := append([]Claim(nil), claims...)
	for k := range out {
		if out[k].Medium == MediumAccepted && CarriedHolds(it, out[k]) {
			continue
		}
		if out[k].Medium == MediumAccepted {
			out[k].Medium = ""
		}
		out[k].Carried = CarriedAcceptance{}
	}
	return out
}

// checkReceipt is the factory's own receipt of one check in a step's notes.
type checkReceipt struct {
	Check    []string  `json:"check"`
	Cwd      string    `json:"cwd"`
	Outcome  string    `json:"outcome"`
	Accepted bool      `json:"accepted"`
	Before   treeState `json:"before"`
	After    treeState `json:"after"`
	// id is the receipt's own identity: a digest of it as written.
	id string
}

// treeState is the checkout a check ran on (verification.Snapshot).
type treeState struct {
	Head        string `json:"head"`
	Fingerprint string `json:"fingerprint"`
}

// text is the tree as one word pair, "" when either half is unknown.
func (t treeState) text() string {
	if t.Head == "" || t.Fingerprint == "" {
		return ""
	}
	return t.Head + " " + t.Fingerprint
}

// checkReceipts are the factory's receipts in notes. A step's model cannot
// write one: its notes are cleared of the factory's lines when it reports
// (run's stage door).
func checkReceipts(notes []string) []checkReceipt {
	var out []checkReceipt
	for _, n := range notes {
		raw, ok := strings.CutPrefix(n, CheckReceiptPrefix)
		if !ok {
			continue
		}
		var r checkReceipt
		if json.Unmarshal([]byte(raw), &r) != nil || len(r.Check) == 0 {
			continue
		}
		sum := sha256.Sum256([]byte(raw))
		r.id = hex.EncodeToString(sum[:])
		out = append(out, r)
	}
	return out
}

// CheckCommand is a check's exact command as one line: each word single
// quoted as a shell reads it, so two commands are the same only when every
// word is.
func CheckCommand(args []string) string {
	if len(args) == 0 {
		return ""
	}
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(parts, " ")
}

// portableArgs is args as a guard's line names them: a program given by its
// full path is named by its file name.
func portableArgs(args []string) []string {
	if len(args) == 0 || !filepath.IsAbs(args[0]) {
		return args
	}
	out := slices.Clone(args)
	out[0] = filepath.Base(out[0])
	return out
}

// CheckReceiptPrefix leads the factory's own receipt of a check in a step's
// notes (cmd/codeaf's stage receipts write it).
const CheckReceiptPrefix = "Check receipt: "

// ReservedNote says whether a note is the factory's own line: an accepted
// shortfall, a guard's unresolved check, a check receipt or a check that
// could not be recorded. A step's model never writes one; its report's
// notes are cleared of them.
func ReservedNote(n string) bool {
	if _, ok := CutAccepted(n); ok {
		return true
	}
	return strings.HasPrefix(n, unresolvedCheckPrefix) || strings.HasPrefix(n, CheckReceiptPrefix) || strings.HasPrefix(n, setupFailurePrefix)
}

// setupFailurePrefix is verification.SetupFailurePrefix, which this package
// cannot import.
const setupFailurePrefix = "Could not record verification:"
