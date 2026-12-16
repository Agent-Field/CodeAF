package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/exec"
	"github.com/charmbracelet/x/ansi"
)

// ONE EXIT LADDER AND ONE RESULT ENVELOPE, for every headless verb this binary
// has: `codeaf do`, `codeaf exec`, and `codeaf run`.
//
// THIS FILE IS THE WHOLE OF BOTH CONTRACTS. It exists because there used to be
// three exit tables, each written where its own command was, and two of them
// said the opposite thing with the same number: `do` exit 1 meant "nothing
// usable came back", `codeaf run` exit 1 meant "it could not be run at
// all", and `exec` returned 2, 3, 4, 5 and 6 and never returned 1. A script
// that branched across any two of them branched WRONG on at least one, and
// there was no way to read the code and find out which — the tables were three
// separate pieces of prose that had never been put side by side.
//
// The `--json` shapes disagreed the same way. `do` called the answer
// `deliverable` and `exec` called it `text`; `do` reported `seconds` and `exec`
// reported `elapsed_ms`; `do` had `settled` and `exec` had `stop`. A tool that
// parsed one could not parse the other, and nothing anywhere said so.
//
// So: one table below, one builder below, and NO COMMAND WRITES AN EXIT NUMBER
// OR AN ENVELOPE FIELD OF ITS OWN. A verb decides what happened — which is its
// own business and nobody else's — and says it as a [stopReason]. What that
// costs the process, and what a caller reads on stdout, are decided here.

// exitStatus ends the process with a particular code and nothing more said. The
// command has already written its result to the right stream; an "error:" line
// after an honest partial answer would only be noise.
type exitStatus int

func (e exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// THE LADDER. Five rungs, and every headless verb leaves on one of them.
//
// The numbers are ordered by how much the caller has to do about it: 0 needs
// nothing, 1 is a machine that was never able to start, and 2, 3 and 4 are
// three different reasons a run that DID start did not land — none of which is
// the other, and all three of which used to share a number somewhere.
const (
	// exitDone: it is done, and what is on stdout is the answer.
	exitDone exitStatus = 0
	// exitCannotRun: it could not be run at all — no key, bad arguments, a store
	// that would not open, a name that is not a program. Nothing was attempted,
	// so nothing was spent and there is nothing on stdout to read.
	//
	// THAT SENTENCE IS A PROMISE AND NOT A DESCRIPTION. A run that started and
	// then failed leaves on exitIncomplete however early it broke, because it
	// may have spent money and what it did manage is worth reading; only a
	// refusal BEFORE any work starts belongs here. `codeaf exec` published a
	// mid-run provider failure on this rung for a while, and a script reading
	// the ladder retried a run that had already cost real money as though it
	// had never begun (execStop).
	exitCannotRun exitStatus = 1
	// exitIncomplete: it ran and it did not finish. Part of the work does not
	// stand — a step failed, a delivery did not land whole, or the run produced
	// nothing at all. Whatever it DID manage is on stdout and is worth reading.
	exitIncomplete exitStatus = 2
	// exitLimit: a limit you set stopped it — the wall, the token budget, the
	// turn cap, or the price you asked to be consulted about. The work was going
	// when it was cut off; raising the limit and running it again is the remedy.
	exitLimit exitStatus = 3
	// exitUnanswered: it needs an answer from you and nobody was there. A
	// headless run has no keyboard, so a question ends it. The question is on
	// stderr verbatim and in `blocked_on`; say the answer in the ask itself and
	// run it again.
	exitUnanswered exitStatus = 4
)

// stopReason is the ONE vocabulary the `stop` field speaks, across all three
// verbs. It is what a script should have been reading all along: the exit code
// says how much is wrong, `stop` says what.
//
// The five words `codeaf exec` already published — done, budget, turn-cap,
// deadline, error — are kept spelled exactly as they were, because harnesses in
// the wild read them. The three that are new name states exec never had.
type stopReason string

const (
	stopDone       stopReason = "done"       // the work is finished and stdout is the answer
	stopError      stopReason = "error"      // it could not be run at all
	stopIncomplete stopReason = "incomplete" // it ran and part of it does not stand
	stopBudget     stopReason = "budget"     // the token budget ran out
	stopTurnCap    stopReason = "turn-cap"   // the turn cap ran out
	stopDeadline   stopReason = "deadline"   // the wall arrived
	stopPrice      stopReason = "price"      // the price crossed what you asked to approve
	stopQuestion   stopReason = "question"   // it asked something and nobody was there
	// stopUnchecked: the work was delivered and NOTHING JUDGED IT. The gate was
	// asked and could not be reached, so the deliverable on stdout stands
	// unread rather than approved.
	//
	// It is its own word on the exit-2 rung rather than a code of its own
	// because scripts are told to branch on `stop` and to read the number only
	// for how much is wrong — and how much is wrong here is exactly what
	// `incomplete` already says: it ran, and part of what it promised (the
	// check) does not stand. A rig that wants the distinction reads this word,
	// or `unjudged` on `do --json`, and gets the reason in the same breath. See
	// store.DeliveryGate.Unjudged and #514.
	stopUnchecked stopReason = "unchecked"
)

// exitRung is one row of the table. The meaning is a full sentence because it
// is the sentence: `internal/manual/chat/running-from-the-terminal.md` prints
// these words and so does the implementation.
type exitRung struct {
	Code exitStatus
	// Meaning is what the number means, in the words a person reads.
	Meaning string
	// Short is the same thing in a clause, for the one line `--help` prints
	// beside each headless verb. It is here rather than typed out in main.go
	// three times, because it WAS typed out three times and the three said
	// different things.
	Short string
	// Stops are the reasons that produce this rung, and they are the only
	// conditions that do. A [stopReason] that appears in no row lands on
	// exitIncomplete, which is the honest answer for "it ran, and this build
	// does not have a better word for how it ended".
	Stops []stopReason
}

// exitLadder is THE TABLE. Every rung, its number, and the conditions that
// produce it, in one place so that a change to any of the three verbs that
// disagrees with it fails by name in TestTheExitLadderIsOneTable.
var exitLadder = []exitRung{
	{
		Code:    exitDone,
		Short:   "done",
		Meaning: "it is done, and what is on stdout is the answer",
		Stops:   []stopReason{stopDone},
	},
	{
		Code:    exitCannotRun,
		Short:   "could not be run at all",
		Meaning: "it could not be run at all — no key, bad arguments, the store would not open",
		Stops:   []stopReason{stopError},
	},
	{
		Code:    exitIncomplete,
		Short:   "ran and did not finish",
		Meaning: "it ran and did not finish: part of the work does not stand",
		Stops:   []stopReason{stopIncomplete, stopUnchecked},
	},
	{
		Code:    exitLimit,
		Short:   "a limit you set stopped it",
		Meaning: "a limit you set stopped it — the wall, the token budget, the turn cap, the price",
		Stops:   []stopReason{stopBudget, stopTurnCap, stopDeadline, stopPrice},
	},
	{
		Code:    exitUnanswered,
		Short:   "needed an answer and nobody was there",
		Meaning: "it needs an answer from you and nobody was there",
		Stops:   []stopReason{stopQuestion},
	},
}

// foldedExitLadder writes the ladder to fit `width` display cells with `indent`
// spaces in front of every line, the first excepted.
func foldedExitLadder(indent, width int) string {
	units := []string{"exit"}
	for _, rung := range exitLadder {
		separator := "· "
		if int(rung.Code) == 0 {
			separator = ""
		}
		units = append(units, fmt.Sprintf("%s%d %s", separator, int(rung.Code), rung.Short))
	}
	room := width - indent
	lines := []string{units[0]}
	for _, unit := range units[1:] {
		last := len(lines) - 1
		// A new line is opened only at a `· `, never inside a rung.
		if !strings.HasPrefix(unit, "· ") ||
			ansi.StringWidth(lines[last])+1+ansi.StringWidth(unit) <= room {
			lines[last] += " " + unit
			continue
		}
		lines = append(lines, unit)
	}
	return strings.Join(lines, "\n"+strings.Repeat(" ", indent))
}

// exitFor is the only reader of the table, and therefore the only place in this
// binary where a stop reason becomes an exit code.
//
// An unknown reason is exitIncomplete rather than exitCannotRun or a panic: a
// run whose ending this build has no word for still RAN, and telling a script
// "it could not be started" about a run that spent money would be worse than
// telling it "something did not land".
func exitFor(stop stopReason) exitStatus {
	for _, rung := range exitLadder {
		for _, named := range rung.Stops {
			if named == stop {
				return rung.Code
			}
		}
	}
	return exitIncomplete
}

// exitMeaning is the sentence beside a number, for anything that prints the
// table. An unknown code renders as nothing, which is the emptiness law.
func exitMeaning(code exitStatus) string {
	for _, rung := range exitLadder {
		if rung.Code == code {
			return rung.Meaning
		}
	}
	return ""
}

// legacyExitCodes is THE ESCAPE HATCH, and it is one line and one release.
//
// `codeaf exec`'s old rungs — 2 budget, 3 turn cap, 4 deadline, 5 error, 6
// finished with nothing to show — are read by harnesses that were written
// against them, and this change moves every one of those numbers. Setting
// CODEAF_EXIT_CODES=legacy puts exec's old table back and CHANGES NOTHING ELSE:
// not `do`, not `run`, not one field of the envelope, not one word on stderr.
//
// IT IS NOT A GENERAL COMPATIBILITY MODE AND MUST NOT BECOME ONE. If a second
// thing is ever tempted to read this variable, that is the signal to give that
// thing its own switch and its own removal date, not to widen this one.
func legacyExitCodes() bool {
	return strings.TrimSpace(env.Get("CODEAF_EXIT_CODES")) == "legacy"
}

// legacyExitCodesHelp is the one line `--help` carries about the hatch. It is
// spelled once so the manual page and the flag table cannot disagree.
const legacyExitCodesHelp = `"legacy" restores ` + "`codeaf exec`" + `'s old 2/3/4/5/6 exit
                       codes for one release, and changes nothing else`

// jsonFlagHelp is the ONE sentence `--json` is described with, on `do`, `exec`
// and `run` alike. It is spelled once for the same reason modelFlagHelp is: the
// three doors return the same object, and three help strings describing it
// would be three chances for one of them to describe it wrongly.
const jsonFlagHelp = "print one machine-readable object instead of the answer: ok says whether the work stands, " +
	"stop says why it ended, answer carries what was produced, files what it wrote, and error the sentence " +
	"when it could not be run at all"

// ---------------------------------------------------------------------------
// The envelope.

// resultEnvelope is THE MACHINE CONTRACT for `--json` and `-o` on `do`, `exec`
// and `run`. One object, on stdout, always parseable, printed even when the run
// failed.
//
// The guarantee, which is also written in the manual: WITHIN A RELEASE A FIELD
// IS NEVER REMOVED AND NEVER CHANGES MEANING. New fields may appear. `error`
// non-empty means the run did not produce an answer; `stop` always names why it
// ended; `ok` is true on exactly the runs that leave with exit 0.
//
// Nothing outside [buildResultEnvelope] may construct one, which is what keeps
// stdout, `-o` and the sentence on stderr from disagreeing — they are three
// renderings of this one object and never three readings of the same facts.
type resultEnvelope struct {
	// OK is the verdict: the work stands. It is true on exactly the runs that
	// leave with exit 0 and false on every other, so a script may branch on
	// either and get the same answer.
	//
	// IT IS NOT `do`'s OLD `settled` FIELD UNDER A NEW NAME, whatever the
	// rename in COMMANDS.md says. `settled` means "nothing this run is waiting
	// for can still move", which is true of a run that asked a question and did
	// nothing — settled: true under exit 4 — and false when the run hands back a
	// tree its own checks could not collect. A caller that read the new name with
	// the old meaning would record every refusal as a success. So `settled` keeps
	// its own meaning in its own field.
	OK bool `json:"ok"`
	// Stop names why it ended, in the one vocabulary above.
	Stop stopReason `json:"stop"`
	// Answer is what was produced, in prose: `do`'s deliverable, `exec`'s text,
	// `run`'s typed output. Empty on a run that produced nothing.
	Answer string `json:"answer"`
	// Files are the paths the run wrote, as the run's own registry recorded
	// them. Never null: a run that wrote nothing carries an empty list, because
	// a caller ranging over null is a caller crashing on a successful run.
	Files []string `json:"files"`
	// Error is why the run COULD NOT BE RUN AT ALL, in the same words a person
	// would have read on stderr, with no wrapped Go chain (plainwords.go).
	// Empty on every run that started, however it ended: a limit that cut a run
	// short and a provider that gave up at turn nine both say why under
	// `incomplete`, beside whatever answer the run had managed.
	Error string `json:"error"`
	envelopeUsage
	// Seconds is how long it took, wall clock.
	Seconds float64 `json:"seconds"`
	// CoreDoneSeconds is when the requested work was FIRST found done, in
	// seconds from the run's start: the first delivery gate that passed or left
	// only a coverage finding — the fix committed, the checks for it still to
	// come. It is omitted when no gate ever said so, and it is the figure a
	// person reads to see how much of the run was the work and how much came
	// after it.
	CoreDoneSeconds float64 `json:"core_done_seconds,omitempty"`
	// Model is the model the work ran on, as the seat ladder resolved it.
	Model string `json:"model"`
	// Steps is how many pieces of work ran: `do`'s nodes, `exec`'s turns. A
	// saved program DOES NOT MEASURE IT, and the key is still there with
	// nothing behind it — a machine contract keeps its keys even where the
	// screen would print nothing, because a caller that reaches for a key which
	// vanished is a caller crashing. `0` here is an absent measurement and not
	// a count of zero, which is why nothing may report it as one.
	Steps int `json:"steps"`
	// Run is the id this invocation minted at the door (internal/trace), and it
	// is the JOIN between this object and everything the run wrote down: the
	// debug record's folder is named after it, and every row the model-call log
	// wrote for this run carries it under the same key.
	//
	// It is here because a developer who wanted a call count went to
	// `~/.codeaf/logs/calls.jsonl` and found nothing on the rows naming which run
	// had written them — so attribution in a file several runs append to was by
	// timestamp alone. Publishing the id is the half that makes the other half
	// usable: `codeaf logs --run <run>` is now a question with an answer.
	Run string `json:"run"`
	// Calls is how many model calls this run made — every attempt that went out
	// on the wire, counted at the one door they all pass through
	// (internal/calllog). It is the figure a person reconstructs by grepping the
	// call log, and it is counted whether or not that log is switched on.
	//
	// A verb that opened no run of its own reports 0, on exactly the terms Steps
	// states above: an absent measurement, never a count of zero.
	Calls int `json:"calls"`
	// Rounds is how many times the run bought MORE WORK after looking at what it
	// had — the growth decisions journaled against this run's jobs
	// (store.JobGrowthRounds). One round is the ordinary shape; eight is a run
	// that kept finding more to do, and it is the number that explains a bill
	// nothing else on this object accounts for.
	//
	// `exec` does not plan and a saved program does not grow, so neither measures
	// it and both report 0 — the same rule again, and the key stays present for
	// both because a caller reaching for a key that vanished is a caller
	// crashing.
	Rounds int `json:"rounds"`
	// Redispatches is how many times one of this run's nodes was re-dispatched
	// IN PLACE after running out of the room it was granted — sent round again
	// to carry on from what it had banked, rather than grown around. It is
	// counted off the journal the way Rounds is (store.NodeRedispatches), for
	// the same reason: a run sharing a durable store with another session must
	// not count that session's re-dispatches as its own.
	//
	// It is the one contract field that is ABSENT rather than zero when it never
	// happened, which is what `omitempty` buys and why it wears it where Rounds
	// does not: a caller of this one is asking whether the run had to send
	// anything round again, and "never" is the key not being there. `exec` and
	// a saved program never set it, so neither ever carries it.
	Redispatches int `json:"redispatches,omitempty"`

	// extra is what one verb carries beyond the contract, and it is two things:
	// the OLD field names, kept readable for one release so that a tool written
	// against `do --json` or `exec --json` keeps working, and the facts only one
	// verb has — `do`'s two seats and the rung that chose each, `run`'s typed
	// output. It is unexported and therefore invisible to the encoder;
	// [resultEnvelope.MarshalJSON] merges it in, and THE CONTRACT ALWAYS WINS a
	// collision, so nothing here can quietly overwrite a field above.
	extra map[string]any
}

// envelopeUsage keeps accounting names and shapes identical across headless doors.
type envelopeUsage struct {
	// SpendUSD is what this run cost, whole, in dollars.
	SpendUSD float64 `json:"spend_usd"`
	// Tokens is what it cost in tokens, prompt and completion.
	Tokens envelopeTokens `json:"tokens"`
}

// envelopeTokens is the token half of the bill. `in` and `out` are the two a
// caller comparing runs actually divides by; `cached` is the share of `in` the
// provider served from its prompt cache — a PART of `in`, never added to it —
// because a benchmark that reads cost per run needs to see what the cache
// saved. It is present at zero like its siblings, so a caller reading one
// object shape across the verbs cannot mistake an old binary for a cheap run.
type envelopeTokens struct {
	In     int `json:"in"`
	Out    int `json:"out"`
	Cached int `json:"cached"`
}

// MarshalJSON writes the contract, then the old spellings underneath it.
func (e resultEnvelope) MarshalJSON() ([]byte, error) {
	// A type with no methods, so this does not call itself.
	type contract resultEnvelope
	encoded, err := json.Marshal(contract(e))
	if err != nil {
		return nil, err
	}
	if len(e.extra) == 0 {
		return encoded, nil
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, err
	}
	for name, value := range e.extra {
		if _, taken := fields[name]; taken {
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		fields[name] = raw
	}
	return json.Marshal(fields)
}

// runResult is what a verb hands the builder: the facts of one run, in nobody's
// vocabulary but this file's. Each of the three verbs fills it from its own
// result type, and that mapping is the only place a verb's private shape and
// the public contract meet.
type runResult struct {
	Stop     stopReason
	Answer   string
	Files    []string
	Error    string
	SpendUSD float64
	// TokensCached is the share of TokensIn the provider served from its prompt
	// cache: a part of TokensIn and never a fourth sum. Every verb fills it,
	// with zero where the provider reported no cache split, so the envelope
	// key is present on every run.
	TokensIn     int
	TokensOut    int
	TokensCached int
	Seconds      float64
	// CoreDoneSeconds is `do`'s fact: when its gate first found the requested
	// work done, read off the journal. `exec` and `run` have no delivery gate
	// and leave it zero, which omits the key.
	CoreDoneSeconds float64
	Model           string
	Steps           int
	Run             string
	Calls           int
	Rounds          int
	Redispatches    int
	// KeptBranch names the branch the run's own work is standing on, on the
	// runs that did not settle whole. It is the answer to "where is the work
	// this run would not land?" — the workspace's own branch, read off the
	// tree once the run is over, because all three headless doors work in
	// place. Empty — and the key with it — when the workspace is no repository
	// or its HEAD is detached, there being no branch a person could check out,
	// and on every run that names no verdict.
	KeptBranch string
	// Verdict is what left the work where KeptBranch names it, in the record's
	// own word: `failed` for a run that broke with nothing to show,
	// `unverified` for one that produced work nobody has judged. Empty only
	// where the door has no such word to say — a `do` run that settled whole —
	// and both keys then stay off the object together.
	Verdict string
	// Extra is this verb's own fields: its old spellings, and whatever it knows
	// that the contract has no room for. Nil for a verb with neither.
	Extra map[string]any
}

// buildResultEnvelope is THE ONE PLACE the machine contract is built, so the
// object written to `--json`, the object written to `-o` and what the exit code
// says cannot drift apart.
func buildResultEnvelope(result runResult) resultEnvelope {
	stop := result.Stop
	if stop == "" {
		// A verb that named no reason: an error says the run never produced an
		// answer, and anything else is a finished run. Guessed here rather than
		// at four call sites, and there is exactly one right guess.
		stop = stopDone
		if strings.TrimSpace(result.Error) != "" {
			stop = stopError
		}
	}
	files := result.Files
	if files == nil {
		files = []string{}
	}
	envelope := resultEnvelope{
		OK:     exitFor(stop) == exitDone,
		Stop:   stop,
		Answer: result.Answer,
		Files:  files,
		Error:  result.Error,
		envelopeUsage: envelopeUsage{SpendUSD: result.SpendUSD,
			Tokens: envelopeTokens{In: result.TokensIn, Out: result.TokensOut, Cached: result.TokensCached}},
		Seconds:         result.Seconds,
		CoreDoneSeconds: result.CoreDoneSeconds,
		Model:           result.Model,
		Steps:           result.Steps,
		Run:             result.Run,
		Calls:           result.Calls,
		Rounds:          result.Rounds,
		Redispatches:    result.Redispatches,
		extra:           result.Extra,
	}
	// WHERE A NON-VERIFIED RUN'S WORK IS STANDING, AND WHAT LEFT IT THERE.
	// Both ride the omitempty spirit of `unjudged` and `judged_by`: a run that
	// settled whole names neither, so the presence of either is itself the
	// answer to "was this work landed?". Each stands on its own — a workspace
	// that is no repository still knows its verdict, and says so with no branch
	// beside it — which is why a script reads them apart and not as one pair.
	// One merge, here, is what keeps `do`, `exec` and `run` saying the same two
	// facts the same way (#1182).
	for name, said := range map[string]string{
		"kept_branch": result.KeptBranch,
		"verdict":     result.Verdict,
	} {
		if strings.TrimSpace(said) == "" {
			continue
		}
		if envelope.extra == nil {
			envelope.extra = map[string]any{}
		}
		envelope.extra[name] = said
	}
	return envelope
}

// envelopeIncomplete is the ONE name for "the reason it did not finish", and it
// is spelled here because two verbs publish it: `codeaf run` when a saved
// program stopped part of the way through, and `codeaf exec` when a limit cut a
// run that had already produced text.
//
// IT IS NOT `error`, AND THAT IS THE WHOLE POINT OF IT. `error` means the run
// never produced an answer at all; a run stopped by its own budget with partial
// text produced one. The limit's diagnostic is worth keeping machine-readable,
// so it gets a field with a documented meaning of its own rather than squatting
// in one whose meaning it contradicts.
const envelopeIncomplete = "incomplete"

// envelopeContract names every field of the contract above, in the order the
// struct declares them. It is here so a test can assert that all three verbs
// return the same keys without restating the list, and so that adding a field
// to the struct without adding it here fails rather than passing silently.
var envelopeContract = []string{
	"ok", "stop", "answer", "files", "error",
	"spend_usd", "tokens", "seconds", "model", "steps",
}

// ---------------------------------------------------------------------------
// The old spellings, one small function per verb, kept beside the contract they
// are deprecated against so that removing them in a release's time is one edit.

// legacyErrandFields are `codeaf do --json`'s field names as they were before
// the envelope. Every one of them is going away after one release; the new
// spelling for each is named in the implementation.
//
// `settled`, `spend_work`, `spend_overhead`, `blocked_on`, `learned`,
// `plan_model`, the two `*_source` fields, `subharness` and `workspace` are NOT
// duplicates of anything in the contract — they are facts only `do` has — and
// they stay for that reason rather than for compatibility.
func legacyErrandFields(outcome headlessOutcome) map[string]any {
	fields := map[string]any{
		"deliverable":    outcome.Deliverable,
		"artifacts":      outcome.Artifacts,
		"spend":          outcome.Spend,
		"spend_work":     outcome.SpendWork,
		"spend_overhead": outcome.SpendOverhead,
		"nodes":          outcome.Nodes,
		"settled":        outcome.Settled,
		// The two seats and the rung that chose each, which is the only way a
		// campaign can read back what actually ran (#166).
		"plan_model":        outcome.PlanModel,
		"model_source":      outcome.ModelSource,
		"plan_model_source": outcome.PlanModelSource,
		"subharness":        outcome.Subharness,
		"workspace":         outcome.workspace,
	}
	// THE CREW THE TASK WAS ROUTED TO, and the third seat beside the two
	// above: the class the task was read as, each seat's model, route and
	// whether it was pinned, and the estimate beside `spend`, which is the
	// actual. Present on every run that was routed, absent on one that
	// failed before a crew existed.
	if strings.TrimSpace(outcome.checkModel) != "" {
		fields["check_model"] = outcome.checkModel
		fields["check_model_source"] = outcome.checkModelSource
	}
	if outcome.crew != nil {
		fields["class"] = string(outcome.crew.Class)
		fields["est_usd"] = outcome.crew.EstUSD
		crew := map[string]any{}
		for _, pick := range outcome.crew.Crew {
			crew[string(pick.Seat)] = map[string]any{
				"model": pick.Model, "provider": pick.Provider, "kind": string(pick.Kind),
				"pinned": pick.Pinned, "est_usd": pick.CostUSD,
			}
		}
		fields["crew"] = crew
		if outcome.crew.Effort != "" {
			fields["effort"] = string(outcome.crew.Effort)
		}
	}
	if fields["artifacts"] == nil {
		fields["artifacts"] = []string{}
	}
	// These two were omitempty and stay omitempty: a caller that tested for the
	// key's presence must keep getting the same answer.
	if strings.TrimSpace(outcome.BlockedOn) != "" {
		fields["blocked_on"] = outcome.BlockedOn
	}
	if len(outcome.Learned) > 0 {
		fields["learned"] = outcome.Learned
	}
	// And omitempty for the same reason: the key appears on exactly the runs
	// nothing judged, so its presence is itself the answer to "was this
	// checked?" — a caller testing for it never has to read the sentence.
	if strings.TrimSpace(outcome.Unjudged) != "" {
		fields["unjudged"] = outcome.Unjudged
	}
	// And its opposite number, on the same terms: the key appears on exactly
	// the runs something judged, so a caller reads the presence of one or the
	// other and never both.
	if strings.TrimSpace(outcome.JudgedBy) != "" {
		fields["judged_by"] = outcome.JudgedBy
	}
	// WHERE A NON-VERIFIED RUN'S WORK IS STANDING, AND WHAT LEFT IT THERE.
	// These two moved to the contract's own builder ([buildResultEnvelope]) so
	// that one merge covers all three verbs; they are set on the runResult and
	// ride the same omitempty spirit as `unjudged` and `judged_by` above.
	if len(outcome.Checklist) > 0 {
		fields["checklist"] = outcome.Checklist
	}
	return fields
}

// legacyExecFields are `codeaf exec --json`'s field names as they were before
// the envelope: `text` is now `answer`, `artifacts` is `files`, `turns` is
// `steps`, `elapsed_ms` is `seconds`, and `usage` is `tokens` plus `spend_usd`.
// All five go away after one release.
func legacyExecFields(outcome *exec.Outcome) map[string]any {
	if outcome == nil {
		return nil
	}
	artifacts := make([]string, len(outcome.Artifacts))
	copy(artifacts, outcome.Artifacts)
	return map[string]any{
		"text":       outcome.Text,
		"artifacts":  artifacts,
		"turns":      outcome.Turns,
		"elapsed_ms": outcome.Elapsed.Milliseconds(),
		"usage":      outcome.Usage,
	}
}
