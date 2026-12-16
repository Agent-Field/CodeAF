package run

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// THE STAGE BRIEF'S LOAD-BEARING RULES, PINNED. Each phrase below is a rule a
// step is held to (the factory's rule checklist names them S01–S34); an edit
// that rewords one has to come here and say so, and an edit that drops one
// fails. The order test holds the brief's shape: the job, the situation, how
// to work (questions included), then what done looks like with its evidence
// rules right before the closing that asks for the report.

func pinnedJob(step string) Job {
	st, _ := factory.ShippedStage(step)
	job := Job{
		Item: factory.Item{
			Kind: factory.KindIssue, Num: 42, Repo: "acme/shop", Title: "Refund counted twice", Body: "The footer total counts a refund twice.",
			Stream:     &factory.Stream{Phases: []factory.Phase{{Name: "plan"}, {Name: "write"}, {Name: "test"}, {Name: "review"}, {Name: "proof"}}},
			ChangeBase: "3f2a9c1b7d0e11aa22bb33cc44dd55ee66ff7788",
		},
		Stage: st, Dir: "/repo", Round: 1,
		Rules: []string{"no new dependencies"}, Notes: []string{"keep the CSV header unchanged"},
		Prior: []factory.StageResult{{Done: true, Output: "Fix Total in export/export.go."}}, PriorNames: []string{"plan"},
	}
	return job
}

func TestTheStageBriefKeepsItsLoadBearingRules(t *testing.T) {
	every := []string{
		"You are the ",                       // S03
		"The line above is this step's goal", // S03
		"Work from what is below and in your work tree, not the network.", // S03
		"do this stage's part",                  // S12
		"Make none of them inside the checkout", // S13
		"rules for this work (follow every one; if the work would break one, stop and ask through ask instead):", // S16
		"notes:\n- keep the CSV header unchanged",        // S18
		"source of truth for what earlier steps changed", // S10
		"how this step finishes: until ",                 // S22
		"what changed, each command you ran with its actual result, what was not run and why, and what remains open",     // S30
		"report a check as run only when its tool output shows execution; label refusals and skipped commands as unrun.", // S26
		"Label inspection as inspection.", // S27
		"Preserve real command exits, including through pipes; a printed exit marker is not a receipt.",                     // S28
		"Numeric totals come from command receipts.",                                                                        // S29
		"Ask the item's manager, through ask, only what the brief and the checkout do not settle, and wait for its answer.", // S25
		"You have no team_post tool; report through stage_result only.",                                                     // S24
	}
	for _, step := range []string{"plan", "write", "test", "review", "proof"} {
		brief := stageBrief(pinnedJob(step))
		for _, want := range every {
			if !strings.Contains(brief, want) {
				t.Errorf("%s brief lost %q", step, want)
			}
		}
		if !strings.HasPrefix(brief, step+": ") || !strings.HasSuffix(brief, briefClosing) { // S01, S32
			t.Errorf("%s brief does not open with its ask and close with stage_result", step)
		}
		if method := factory.StageMethod(pinnedJob(step).Stage); !strings.Contains(brief, method) { // S14
			t.Errorf("%s brief lost its method", step)
		}
	}
	checks := map[string][]string{
		"test": {"Run each required command on its own in the foreground in the job checkout", "Do not change unrelated code to make a check pass", // S04
			"go test -json -count=1", "leave any new or unverified failure unresolved", "do not work around it"}, // S05
		"proof":  {"Supply publish_summary: up to three complete PR-ready bullets", "no personal names", `add a note starting "Not checked here:"`, "A claim you could not show stays a claim.", "claims made so far; confirm or correct each in your own claims, rather than inventing new ones:", "every claim needs its evidence"}, // S31, S20, S23
		"review": {"findings counts only what is still wrong once this round's own fixes are in"},                                                                                                                                                                                                                                     // S23
		"plan":   {briefPlanWrite, briefPlanFiles},                                                                                                                                                                                                                                                                                    // S17
	}
	for step, wants := range checks {
		job := pinnedJob(step)
		if step == "test" {
			job.Dir = goModuleDir(t)
		}
		if step == "proof" {
			job.Prior = append(job.Prior, factory.StageResult{Done: true, Claims: []factory.Claim{{Text: "refunds count once", OK: true, Evidence: "go test ok"}}})
			job.PriorNames = append(job.PriorNames, "write")
		}
		brief := stageBrief(job)
		for _, want := range wants {
			if !strings.Contains(brief, want) {
				t.Errorf("%s brief lost %q", step, want)
			}
		}
	}
	if strings.Contains(stageBrief(pinnedJob("write")), "publish_summary") {
		t.Error("publication fields leaked into write")
	}
}

func TestTheStageBriefReadsJobSituationMethodThenDoneBesideTheReport(t *testing.T) {
	for _, step := range []string{"write", "test", "review"} {
		job := pinnedJob(step)
		brief := stageBrief(job)
		order := []string{
			stageAsk(job), "You are the " + step + " step", stagePlace(job), // the job
			"issue #42 · Refund counted twice", "notes:", "the plan (from the plan step):", // the situation
			factory.StageMethod(job.Stage), "rules for this work", "scratch: ", briefAsk, // how to work
			"how this step finishes:", "Evidence rules:", briefClosing, // done, its evidence, the report
		}
		at := -1
		for _, part := range order {
			i := strings.Index(brief, part)
			if i < 0 {
				t.Fatalf("%s brief lacks %q", step, part)
			}
			if i < at {
				t.Errorf("%s brief: %q comes before the part it should follow", step, part)
			}
			at = i
		}
		if step == "test" && strings.Index(brief, "Run checks required by the repository") > strings.Index(brief, "how this step finishes:") {
			t.Error("how checks are run must come before what done looks like")
		}
	}
}

// The fixed wording a step pays for on every brief, with an item that says
// nothing: a ceiling so the brief cannot quietly regrow.
func TestTheStageBriefsFixedWordsStayWithinBudget(t *testing.T) {
	budgets := map[string]int{"write": 1600, "review": 1900, "test": 2000}
	for step, most := range budgets {
		st, _ := factory.ShippedStage(step)
		brief := stageBrief(Job{Item: factory.Item{Num: 1, Kind: factory.KindIssue}, Stage: st, Round: 1})
		if len(brief) > most {
			t.Errorf("%s brief with an empty item is %d bytes, budget %d", step, len(brief), most)
		}
	}
}

// goModuleDir is a checkout that is a Go module, whose Test brief names the
// Go comparison the factory itself also runs.
func goModuleDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module acme/shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestAnotherLanguagesTestBriefComparesWithTheBaseWithoutGo: a checkout that
// is not a Go module is told the same comparison in its own commands, and no
// Go command (job 36's Python repository was told how to run go test).
func TestAnotherLanguagesTestBriefComparesWithTheBaseWithoutGo(t *testing.T) {
	job := pinnedJob("test")
	job.Dir = t.TempDir()
	brief := stageBrief(job)
	for _, want := range []string{"run the same command from the same repository-relative directory in a separate clean worktree at the pinned base commit " + job.Item.ChangeBase,
		"leave any new or unverified failure unresolved", "do not work around it", "do not prove it again"} {
		if !strings.Contains(brief, want) {
			t.Errorf("the brief lost %q", want)
		}
	}
	if strings.Contains(brief, "go test") {
		t.Error("a repository that is not a Go module was told to run go test")
	}
}

// Job 13's third Proof brief listed the same receipts three times over.
func TestTheBriefListsEachNoteOnce(t *testing.T) {
	job := pinnedJob("proof")
	receipt := `Command receipt: {"command":"make test","outcome":"failed"}`
	job.Notes = []string{"keep the CSV header unchanged", receipt, "  " + receipt + " ", receipt, "keep the CSV header unchanged"}
	brief := stageBrief(job)
	if n := strings.Count(brief, receipt); n != 1 {
		t.Fatalf("the receipt is listed %d times:\n%s", n, brief)
	}
	if !strings.Contains(brief, "notes:\n- keep the CSV header unchanged\n- "+receipt) {
		t.Fatalf("the notes lost their first-seen order:\n%s", brief)
	}
}
