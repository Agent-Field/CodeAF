package run

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/verification"
)

// A PERSON READS A SENTENCE, NEVER THE COMMAND. Task A of the third live run
// asked in its Needs you row: "test is not green after 3 rounds: verification
// blocked: cd /Users/ron/…/factory-demo-211 && echo "== bare go version:"; go
// version; …" — the raw shell lines its checks ran, paths and all. The
// question says how many checks were not confirmed to pass; the commands stay
// on the step's own record, where its chat and its next round read them.
func TestAStepOutOfRoundsOnItsChecksAsksInASentence(t *testing.T) {
	res := factory.StageResult{Notes: []string{
		verification.FailurePrefix + ` cd /Users/ron/work/factory-demo-211 && echo "== bare go version:"; go version · completed; no later measured covering pass`,
		verification.FailurePrefix + ` cd /Users/ron/work/factory-demo-211 && unset -f go && go test -count=1 ./... · completed; no later measured covering pass`,
	}}
	note, why := stepShort("test", factory.Stage{Name: "test", Until: "green", Max: 3}, 3, res)
	if note != "test is not green after 3 rounds" {
		t.Fatalf("note = %q", note)
	}
	for _, leak := range []string{"cd ", "&&", "/Users/", "go test", "unset"} {
		if strings.Contains(why, leak) {
			t.Fatalf("the person's question carries the command (%q): %q", leak, why)
		}
	}
	if why != "2 checks it ran were not confirmed to pass" {
		t.Fatalf("why = %q", why)
	}
	// The step's own record keeps the commands.
	if got := shortfall(res); !strings.Contains(got, "go test -count=1 ./...") {
		t.Fatalf("the record lost the commands: %q", got)
	}
	one := factory.StageResult{Notes: res.Notes[:1]}
	if _, why := stepShort("test", factory.Stage{Name: "test", Until: "green", Max: 3}, 3, one); why != "1 check it ran was not confirmed to pass" {
		t.Fatalf("one check reads %q", why)
	}
}

// A STEP THAT SAYS WHY IT IS NOT DONE IS ASKED ABOUT IN ITS OWN WORDS (live
// round 5): a write round that changed nothing answered done: false with why no
// change was needed, as its retry asks it to, and the person was asked about
// "no result". The step is still not done and still asks; the question says
// the reason the step gave, never a path from it.
func TestAStepThatSaysWhyItIsNotDoneIsAskedAboutInItsWords(t *testing.T) {
	write := factory.Stage{Name: "write", Until: "done", Max: 2}
	res := factory.StageResult{Output: "No change is needed and none was made. Job 3 is a read-only check of /Users/ron/work/stochastic-qc-3.\n\nCommands run: git diff"}
	note, why := stepShort("write", write, 2, res)
	if note != "write is not done after 2 rounds" || why != "No change is needed and none was made" {
		t.Fatalf("question = %q: %q", note, why)
	}
	for _, named := range []string{
		"/Users/ron/work/stochastic-qc-3 is clean, so nothing was written", "internal/x.go already says it", `C:\work\x is clean`,
		// Review of live round 5: a bare command and a bare file name.
		"make test passes, so nothing was changed", "Ran make test and nothing failed", "README.md already has the heading",
		"Nothing changed after --dry-run", "The heading is in README already: run_check reports it",
		// Integrator review of live round 6: a command in any case, and one
		// outside the first list, is still a command.
		"Make test passes, so nothing was changed", "Ran PYTEST and nothing failed", "Npm test passes and nothing was changed",
		"Ran tsc and eslint and both passed", "Ruff check is clean so nothing was written", "Ran Jest and Vitest with no failures",
	} {
		if _, why := stepShort("write", write, 2, factory.StageResult{Output: named}); why != "no result" {
			t.Fatalf("a reason naming a path reached the question: %q", why)
		}
	}
	if _, why := stepShort("write", write, 2, factory.StageResult{Output: "Write stage, final — no change is needed and none was written. The issue is empty."}); why != "Write stage, final — no change is needed and none was written" {
		t.Fatalf("a plain sentence with a dash reads %q", why)
	}
	// A reason in plain English that shares a word with a tool is a reason.
	for _, plain := range []string{"Could not find the schema the issue names", "The node that serves the cache is down", "Sort order is already what the issue asks"} {
		if _, why := stepShort("write", write, 2, factory.StageResult{Output: plain}); why != plain {
			t.Fatalf("a plain reason was dropped: %q reads %q", plain, why)
		}
	}
	if _, why := stepShort("write", write, 2, factory.StageResult{}); why != "no result" {
		t.Fatalf("a round that said nothing reads %q", why)
	}
}
