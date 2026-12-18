package run

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/verification"
)

// Diff is what a worker reports after its runner moved a job from prev to
// cur: THE RUNNER'S WRITES, AS A REPORT. The runner writes a local copy of the
// job; Diff reads what changed there in the vocabulary [ApplyReport] takes, so
// the server's copy follows without the runner knowing it is remote. ok is
// false when nothing worth sending changed.
//
// Two things are never reported, because they are a person's on the server:
// the job's state (the server moves it on the person's verbs, and on done) and
// an approve step passing (only the person's answer passes it).
func Diff(prev, cur factory.Item) (factory.RunReport, bool) {
	ps, cs := streamOf(prev), streamOf(cur)
	var r factory.RunReport
	if cur.ModelQuote != nil && !reflect.DeepEqual(prev.ModelQuote, cur.ModelQuote) {
		r.ModelQuote = cur.ModelQuote
	}
	if !reflect.DeepEqual(prev.FollowUp, cur.FollowUp) {
		r.FollowUp = cur.FollowUp
	}
	if pipelineMoved(prev, cur) {
		r.Pipeline = &factory.PipelineChange{Stages: cur.Stages, Phases: cs.Phases}
	}
	if !reflect.DeepEqual(prev.Change, cur.Change) {
		r.Change = cur.Change
	}
	if prev.ChangeBase != cur.ChangeBase {
		r.ChangeBase = cur.ChangeBase
	}
	if prev.HeadCommit != cur.HeadCommit {
		r.HeadCommit = cur.HeadCommit
	}
	if !reflect.DeepEqual(prev.PublishStatus, cur.PublishStatus) {
		r.Publishing = cur.PublishStatus
	}
	r.Stages = stepsMoved(ps.Phases, cs.Phases)
	r.Log = newLines(ps.Log, cs.Log)
	if cur.State == factory.StateLanded || cur.State == factory.StateShipped {
		r.Log = unlanded(r.Log)
	}
	if spent := cs.Spent - ps.Spent; spent > 0 {
		// Table growth is booked by ApplyReport. Cost carries only work
		// outside those steps, such as the manager's own calls.
		for _, ph := range cs.Phases {
			if ph.RoundCosts == nil {
				continue
			}
			before := 0.0
			for _, old := range ps.Phases {
				if old.Name == ph.Name {
					before = old.StepCost()
					break
				}
			}
			spent -= max(0, ph.StepCost()-before)
		}
		r.Cost = max(0, spent)
	}
	r.Models = modelDelta(ps.Models, cs.Models)
	r.Claims = append(claimsMoved(prev.Proof, cur.Proof), claimsMoved(prev.Policy, cur.Policy)...)
	r.Question, r.QuestionKind = asked(prev, cur, r.Log)
	if cur.PullRequest != nil && !reflect.DeepEqual(prev.PullRequest, cur.PullRequest) {
		pr := *cur.PullRequest
		r.PR = &pr
	}
	if cur.Publish != prev.Publish {
		r.Publish = cur.Publish
	}
	if cur.CommentURL != prev.CommentURL {
		r.CommentURL = cur.CommentURL
	}
	if room := strings.TrimSpace(cs.Room); room != "" && room != strings.TrimSpace(ps.Room) {
		r.Room = room
	}
	if strings.TrimSpace(cur.Talk) != strings.TrimSpace(prev.Talk) {
		r.Talk = cur.Talk
	}
	if len(cur.Notes) > len(prev.Notes) && reflect.DeepEqual(cur.Notes[:len(prev.Notes)], prev.Notes) {
		r.Notes = append([]string(nil), cur.Notes[len(prev.Notes):]...)
	}
	r.Merge = mergeMoved(prev, cur)
	if cur.AgentField != nil && !reflect.DeepEqual(prev.AgentField, cur.AgentField) {
		run := *cur.AgentField
		r.AgentField = &run
	}
	for name, run := range cur.AgentFieldSteps {
		if run == nil || reflect.DeepEqual(prev.AgentFieldSteps[name], run) {
			continue
		}
		if r.AgentFieldSteps == nil {
			r.AgentFieldSteps = map[string]*factory.AgentFieldRun{}
		}
		cp := *run
		r.AgentFieldSteps[name] = &cp
	}
	// Retry counters reset when local work completes, including publication
	// and observed-head rechecks. Transport identity stays on the held attempt;
	// the service derives acknowledgement from the accepted completion.
	if r.FollowUp != nil && prev.FollowUp != nil && r.FollowUp.Attempt == 0 && prev.FollowUp.Attempt > 0 {
		f := *r.FollowUp
		f.Attempt = prev.FollowUp.Attempt
		r.FollowUp = &f
	}
	r.Log = without(r.Log, echoes(prev, r))
	return r, !reflect.DeepEqual(r, factory.RunReport{})
}

// modelDelta is what cur recorded since prev, per model. A model whose
// figures did not grow is left out. A drop is not reported: a new run starts
// its own split on the server when the run is queued.
func modelDelta(prev, cur []factory.ModelUse) []factory.ModelUse {
	old := map[string]factory.ModelUse{}
	for _, row := range prev {
		old[row.Model] = row
	}
	var out []factory.ModelUse
	for _, row := range cur {
		was := old[row.Model]
		d := factory.ModelUse{
			Model: row.Model, USD: row.USD - was.USD, Calls: row.Calls - was.Calls,
			Input: row.Input - was.Input, Output: row.Output - was.Output,
		}
		if d.USD < 0 {
			d.USD = 0
		}
		if d.Calls < 0 {
			d.Calls = 0
		}
		if d.Input < 0 {
			d.Input = 0
		}
		if d.Output < 0 {
			d.Output = 0
		}
		if d.USD > 0 || d.Calls > 0 || d.Input > 0 || d.Output > 0 {
			out = append(out, d)
		}
	}
	return out
}

// echoes are the log lines the server writes itself when it applies r (a
// step's first line, its claims, the question), found by applying r to a copy
// of prev. The runner wrote the same lines here; sending them too would say
// each twice.
func echoes(prev factory.Item, r factory.RunReport) []factory.LogLine {
	raw, err := json.Marshal(prev)
	if err != nil {
		return nil
	}
	var sim factory.Item
	if json.Unmarshal(raw, &sim) != nil {
		return nil
	}
	sim.State = factory.StateRunning
	r.Log = nil
	if ApplyReport(&sim, r, time.Time{}) != nil {
		return nil
	}
	return newLines(streamOf(prev).Log, streamOf(sim).Log)
}

// without is lines less one line of the same tone and words for each echo.
func without(lines, echoes []factory.LogLine) []factory.LogLine {
	var kept []factory.LogLine
	for _, l := range lines {
		i := slices.IndexFunc(echoes, func(e factory.LogLine) bool { return e.Tone == l.Tone && e.Text == l.Text })
		if i >= 0 {
			echoes = slices.Delete(echoes, i, i+1)
			continue
		}
		kept = append(kept, l)
	}
	return kept
}

func streamOf(it factory.Item) factory.Stream {
	if it.Stream == nil {
		return factory.Stream{}
	}
	return *it.Stream
}

// pipelineMoved says the runner reshaped the job: its stages, or the names of
// its run's phases in order.
func pipelineMoved(prev, cur factory.Item) bool {
	if !reflect.DeepEqual(prev.Stages, cur.Stages) {
		return true
	}
	p, c := streamOf(prev).Phases, streamOf(cur).Phases
	if len(p) != len(c) {
		return true
	}
	for i := range p {
		if p[i].Name != c[i].Name {
			return true
		}
	}
	return false
}

// unlanded leaves the landing's own line out: done lands the job on the
// server ([FinishReport]), which says it there, and a line said twice is a lie
// about what happened.
func unlanded(lines []factory.LogLine) []factory.LogLine {
	var kept []factory.LogLine
	for _, l := range lines {
		if l.Text != sayLanded && l.Text != logShippedHabit {
			kept = append(kept, l)
		}
	}
	return kept
}

// stepsMoved is each phase whose state, round, start or result changed. An
// approve step is never reported: its question puts it waiting, and the
// person's answer on the server passes it or sends it back.
func stepsMoved(prev, cur []factory.Phase) []factory.StageReport {
	was := map[string]factory.Phase{}
	for _, ph := range prev {
		was[ph.Name] = ph
	}
	var out []factory.StageReport
	for _, ph := range cur {
		old, seen := was[ph.Name]
		if seen && reflect.DeepEqual(old.RoundCosts, ph.RoundCosts) && old.SkipReason == ph.SkipReason && old.Chat == ph.Chat && old.State == ph.State && old.Round == ph.Round && old.RoundLimit == ph.RoundLimit && reflect.DeepEqual(old.Verification, ph.Verification) && old.Started.Equal(ph.Started) && reflect.DeepEqual(old.Result, ph.Result) && reflect.DeepEqual(old.Rounds, ph.Rounds) && reflect.DeepEqual(old.Failure, ph.Failure) && reflect.DeepEqual(old.Copies, ph.Copies) && reflect.DeepEqual(old.Checks, ph.Checks) {
			continue
		}
		if ph.Kind == factory.StageGate && ph.State != factory.PhaseSkipped {
			continue
		}
		step := factory.StageReport{RoundCosts: maps.Clone(ph.RoundCosts), RoundModelCosts: factory.CloneRoundModelCosts(ph.RoundModelCosts), Name: ph.Name, Chat: ph.Chat, SkipReason: ph.SkipReason, State: ph.State, Round: ph.Round, RoundLimit: ph.RoundLimit, Verification: ph.Verification, Started: ph.Started, Copies: ph.Copies, Checks: ph.Checks}
		if ph.State != factory.PhaseSkipped && ph.Result != nil && (!seen || !reflect.DeepEqual(old.Result, ph.Result)) {
			res := *ph.Result
			res.Edit = nil
			// The service decides Auto on its own copy. Send the original
			// unresolved checks, including their receipts, so it can bind
			// them to that result or leave them unresolved after a mode change.
			if a := ph.Accepted; a != nil && a.By == factory.AcceptedByAuto && ph.State == factory.PhaseDone {
				res.Notes = nil
				for _, note := range ph.Result.Notes {
					if _, accepted := factory.CutAccepted(note); !accepted {
						res.Notes = append(res.Notes, note)
					}
				}
				for _, check := range a.Checks {
					res.Notes = append(res.Notes, verification.FailurePrefix+" "+check.Words)
				}
			}
			step.Result = &res
		}
		if len(ph.Rounds) > 0 && (!seen || !reflect.DeepEqual(old.Rounds, ph.Rounds)) {
			step.Rounds = append([]factory.RoundLine(nil), ph.Rounds...)
		}
		if ph.Failure != nil && (!seen || !reflect.DeepEqual(old.Failure, ph.Failure)) {
			f := *ph.Failure
			step.Failure = &f
		}
		out = append(out, step)
	}
	return out
}

// newLines is the log lines cur added after the last line prev had. The log
// is bounded, so the old tail is found by its last line rather than by count;
// a tail that scrolled away entirely sends the whole of cur.
func newLines(prev, cur []factory.LogLine) []factory.LogLine {
	if len(prev) == 0 {
		return append([]factory.LogLine(nil), cur...)
	}
	last := prev[len(prev)-1]
	for i := len(cur) - 1; i >= 0; i-- {
		if cur[i] == last {
			return append([]factory.LogLine(nil), cur[i+1:]...)
		}
	}
	return append([]factory.LogLine(nil), cur...)
}

// claimsMoved is each claim in cur that prev did not hold as it is now.
func claimsMoved(prev, cur []factory.Claim) []factory.Claim {
	var out []factory.Claim
	for _, cl := range cur {
		held := false
		for _, p := range prev {
			if p.Same(cl) {
				held = true
				break
			}
		}
		if !held {
			out = append(out, cl)
		}
	}
	return out
}

// asked is the question cur puts to the person, when it is a new one: the
// step it came from, its words and options, and its kind.
func asked(prev, cur factory.Item, lines []factory.LogLine) (*factory.Asked, string) {
	if cur.State != factory.StateNeedsYou || strings.TrimSpace(cur.Question) == "" {
		return nil, ""
	}
	// AN AGENTFIELD RUN'S APPROVAL TRAVELS AS THE RUN: the factory reads the
	// wait off the run record it is sent ([SyncAgentFieldWait]).
	if cur.QKind == factory.QKindAgentField {
		return nil, ""
	}
	// THE SAME WORDS CAN BE A NEW ASK: a step sent back can finish between two
	// reports, and the factory took the answered question down. Its new log line
	// is what tells the two apart.
	if prev.State == factory.StateNeedsYou && prev.Question == cur.Question && !askedAgain(lines, cur.Question) {
		return nil, ""
	}
	q := factory.Asked{Question: cur.Question}
	if a := cur.Asking; a != nil {
		q.Stage, q.Options, q.Pick, q.Why, q.At = a.Stage, a.Options, a.Pick, a.Why, a.At
	} else if s := cur.Stream; s != nil && s.Cur >= 0 && s.Cur < len(s.Phases) {
		q.Stage = s.Phases[s.Cur].Name
	}
	if cur.QKind == factory.QKindSpendStopped {
		q.Stage = ""
		q.Options = []string{"yes", "no"}
	}
	return &q, cur.QKind
}

// askedAgain says the new log lines hold this question's ask.
func askedAgain(lines []factory.LogLine, question string) bool {
	for _, l := range lines {
		if l.Tone == "ask" && l.Text == question {
			return true
		}
	}
	return false
}
