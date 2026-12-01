package factory

import "strings"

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

// AcceptStep records the person's acceptance on the step's saved result and
// answers what was accepted. Each unresolved check becomes an accepted one,
// word for word, so a later step's guard can tell the same failure from a new
// one; a shortfall with no failing check (open findings, a claim not shown)
// is kept as why. The result's own done, exit and findings stay as reported.
func AcceptStep(ph *Phase, why string) []string {
	if ph.Result == nil {
		ph.Result = &StageResult{}
	}
	var accepted []string
	notes := make([]string, 0, len(ph.Result.Notes)+1)
	for _, n := range ph.Result.Notes {
		if rest, ok := strings.CutPrefix(n, unresolvedCheckPrefix); ok {
			rest = strings.TrimSpace(rest)
			accepted = append(accepted, rest)
			n = AcceptedPrefix + " " + rest
		}
		notes = append(notes, n)
	}
	if len(accepted) == 0 {
		if why = strings.TrimSpace(why); why == "" {
			why = ph.Name + " as it stands"
		}
		accepted = append(accepted, why)
		notes = append(notes, AcceptedPrefix+" "+why)
	}
	ph.Result.Notes = notes
	return accepted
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

// AcceptedSteps lists every accepted shortfall on the job's finished steps,
// in step order. A step sent back to run again has a new result and no
// acceptance.
func AcceptedSteps(it Item) []AcceptedStep {
	if it.Stream == nil {
		return nil
	}
	var out []AcceptedStep
	for _, ph := range it.Stream.Phases {
		if ph.State != PhaseDone || ph.Result == nil {
			continue
		}
		var what []string
		for _, n := range ph.Result.Notes {
			if rest, ok := CutAccepted(n); ok {
				what = append(what, strings.TrimSpace(rest))
			}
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

// stepAccepted says the step's result carries an acceptance.
func stepAccepted(ph Phase) bool {
	if ph.Result == nil {
		return false
	}
	for _, n := range ph.Result.Notes {
		if _, ok := CutAccepted(n); ok {
			return true
		}
	}
	return false
}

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

// CarryAccepted is claims with each failing one that restates a check accepted
// on an earlier finished step ([AcceptedSteps]) carried as accepted: medium
// [MediumAccepted], never policy, and evidence saying where it was accepted.
// A claim matches by the accepted check's own command, word for word. Every
// other claim is as it was.
func CarryAccepted(it Item, claims []Claim) []Claim {
	type check struct{ step, what, command string }
	var checks []check
	for _, s := range AcceptedSteps(it) {
		for _, what := range s.What {
			if command := acceptedCommand(what); command != "" {
				checks = append(checks, check{s.Step, what, command})
			}
		}
	}
	if len(checks) == 0 {
		return claims
	}
	out := append([]Claim(nil), claims...)
	for i, cl := range out {
		if cl.OK || cl.Medium == MediumAccepted {
			continue
		}
		said := plainWords(cl.Text + " " + cl.Evidence)
		for _, c := range checks {
			if strings.Contains(said, c.command) {
				out[i].Medium = MediumAccepted
				out[i].Evidence = "Accepted as it stands on " + c.step + ": " + c.what
				break
			}
		}
	}
	return out
}

// acceptedCommand is the command an accepted unresolved check names, as plain
// words (`'python3' '-m' 'pytest' '-q' (in …) · failed` is `python3 -m pytest
// -q`), or "" when what was accepted is not a check.
func acceptedCommand(what string) string {
	what = strings.TrimSpace(what)
	if !strings.HasPrefix(what, "'") {
		return ""
	}
	var words []string
	for rest := what; strings.HasPrefix(rest, "'"); {
		end := strings.Index(rest[1:], "'")
		if end < 0 {
			return ""
		}
		words = append(words, rest[1:end+1])
		rest = strings.TrimLeft(rest[end+2:], " ")
	}
	return plainWords(strings.Join(words, " "))
}

// plainWords is s lowercased, its quotes and backticks dropped and its spaces
// made single, so a command reads the same however a claim quoted it.
func plainWords(s string) string {
	s = strings.NewReplacer("`", "", "'", "", `"`, "").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}
