package factory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ChoiceAccept is the person's fourth answer to a step that stopped short:
// the step counts as finished as it stands, and the run goes on.
const ChoiceAccept = "accept"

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
// accepted: Test, Review and Proof, before anything is published. A step
// that makes the work (plan, write), one that never reported, a check the
// machine could not finish, and everything after publish cannot.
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
	if ph.Result == nil || (ph.Verification != nil && ph.Verification.State == "incomplete") {
		return false
	}
	if ph.Kind != "" && ph.Kind != StageChat {
		return false
	}
	until := ""
	if j := StageIndex(it.Stages, ph.Name); j >= 0 {
		st := it.Stages[j]
		if (st.Kind != "" && st.Kind != StageChat) || IsCIRepairStage(st) {
			return false
		}
		until = strings.TrimSpace(st.Until)
	}
	switch until {
	case UntilGreen, UntilNoNewFailures, UntilClean, UntilProven:
	default:
		return false
	}
	r := ph.Result
	return r.Done || r.Findings > 0 || len(r.Claims) > 0 || len(unresolvedChecks(r.Notes)) > 0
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
	Round  int             `json:",omitempty"`
	At     time.Time       `json:",omitzero"`
	Checks []AcceptedCheck `json:",omitempty"`
	Why    string          `json:",omitempty"`
	// Result is the digest of the result accepted ([acceptedResult]): a step
	// whose result is replaced is not the step accepted.
	Result string `json:",omitempty"`
}

// AcceptedCheck is one failing check the owner accepted: its exact command
// and the guard's own line for it.
type AcceptedCheck struct {
	Args  []string
	Words string
}

// AcceptStep records the person's acceptance on the step, at now, and
// answers what was accepted. Each unresolved check the factory's guard
// recorded becomes an accepted one, word for word and by its exact command,
// so a later step's guard can tell the same failure from a new one; a
// shortfall with no failing check (open findings, a claim not shown) is kept
// as why. The record ([Phase.Accepted]) is the acceptance; the notes it
// rewrites are what a reader sees. The result's own done, exit and findings
// stay as reported.
func AcceptStep(ph *Phase, why string, now time.Time) []string {
	if ph.Result == nil {
		ph.Result = &StageResult{}
	}
	rec := &StepAcceptance{Round: ph.Round, At: now, Why: strings.TrimSpace(why)}
	var accepted []string
	notes := make([]string, 0, len(ph.Result.Notes)+1)
	for _, n := range ph.Result.Notes {
		if rest, ok := strings.CutPrefix(n, unresolvedCheckPrefix); ok {
			rest = strings.TrimSpace(rest)
			accepted = append(accepted, rest)
			rec.Checks = append(rec.Checks, AcceptedCheck{Args: checkArgs(rest), Words: rest})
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
	ph.Accepted = rec
	return accepted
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
		Done     bool
		Exit     int
		Findings int
		Claims   []Claim
		Output   string
	}{r.Done, r.Exit, r.Findings, r.Claims, r.Output})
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

// AcceptedStep is one finished step the person accepted short of its rule.
type AcceptedStep struct {
	Step string
	What []string
}

// AcceptedSteps lists every acceptance that holds on the job's finished
// steps ([acceptanceOf]), in step order: each check accepted, word for word,
// or why when none was. A note saying a step was accepted is not one.
func AcceptedSteps(it Item) []AcceptedStep {
	if it.Stream == nil {
		return nil
	}
	var out []AcceptedStep
	for _, ph := range it.Stream.Phases {
		a := acceptanceOf(ph)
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
			out = append(out, AcceptedStep{Step: ph.Name, What: what})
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
	if !cl.OK && kind == OverrideProof && cl.Medium == MediumAccepted {
		// Carried as accepted from an earlier step ([CarryAccepted]).
		return true
	}
	if cl.OK || kind != OverrideProof || it.Stream == nil {
		return false
	}
	key := ClaimKey(cl.Text)
	accepted := false
	for _, ph := range it.Stream.Phases {
		if ph.Result == nil {
			continue
		}
		for _, reported := range ph.Result.Claims {
			if reported.OK || reported.Medium == "policy" || ClaimKey(reported.Text) != key {
				continue
			}
			if ph.State != PhaseDone || !stepAccepted(ph) {
				return false
			}
			accepted = true
		}
	}
	return accepted
}

// stepAccepted says the step holds an acceptance ([acceptanceOf]).
func stepAccepted(ph Phase) bool { return acceptanceOf(ph) != nil }

// ── A FAILURE THE OWNER ACCEPTED IS CARRIED INTO LATER STEPS AS ACCEPTED ────
//
// Test accepted as it stands with a required check failing on base too, and
// Proof restated that failure as a failing claim, filed as a repository
// policy row, which no acceptance reaches: Proof could never pass (live round
// 6). A failing claim that restates a check accepted on an earlier step is
// the owner's acceptance, not a new finding.

// MediumAccepted marks a claim the factory carried as accepted
// ([CarryAccepted]). Only the factory sets it: a step's report that names it
// is read as an ordinary claim.
const MediumAccepted = "accepted"

// CarryAccepted is the step's claims with each failing one tied to a check
// the owner accepted carried as accepted: medium [MediumAccepted], with
// evidence saying where it was accepted. A claim is tied by its [Claim.Check]
// alone, never its text: it names, word for word, a check this step's own
// factory receipt measured failing as an accepted one, and that check is one
// an acceptance on an earlier finished step recorded ([AcceptedSteps]). A
// policy row is never carried: the repository's rules stay hard. Every other
// claim is as it was.
func CarryAccepted(it Item, res StageResult) []Claim {
	type held struct {
		step string
		AcceptedCheck
	}
	var checks []held
	if it.Stream != nil {
		for _, ph := range it.Stream.Phases {
			if a := acceptanceOf(ph); a != nil {
				for _, c := range a.Checks {
					checks = append(checks, held{ph.Name, c})
				}
			}
		}
	}
	out := append([]Claim(nil), res.Claims...)
	if len(checks) == 0 {
		return out
	}
	measured := acceptedReceipts(res.Notes)
	for i, cl := range out {
		if cl.OK || cl.Medium == "policy" || cl.Medium == MediumAccepted || cl.Check == "" {
			continue
		}
		for _, r := range measured {
			if cl.Check != CheckCommand(r) && cl.Check != CheckCommand(portableArgs(r)) {
				continue
			}
			for _, c := range checks {
				if slices.Equal(c.Args, portableArgs(r)) || slices.Equal(c.Args, r) {
					out[i].Medium = MediumAccepted
					out[i].Evidence = "Accepted as it stands on " + c.step + ": " + c.Words
					break
				}
			}
			break
		}
	}
	return out
}

// acceptedReceipts are the exact commands of the checks the factory measured
// failing in this step and marked as accepted ones, read from its own check
// receipts. A step's model cannot write a receipt: its notes are cleared of
// the factory's lines when it reports (run's stage door).
func acceptedReceipts(notes []string) [][]string {
	var out [][]string
	for _, n := range notes {
		raw, ok := strings.CutPrefix(n, CheckReceiptPrefix)
		if !ok {
			continue
		}
		var r struct {
			Check    []string `json:"check"`
			Outcome  string   `json:"outcome"`
			Accepted bool     `json:"accepted"`
		}
		if json.Unmarshal([]byte(raw), &r) != nil || !r.Accepted || r.Outcome == "passed" || len(r.Check) == 0 {
			continue
		}
		out = append(out, r.Check)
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
