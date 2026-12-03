package pipeline

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A STEP MAY PIN ITS MODEL IN THE FILE: read, written back and compiled to the
// runner's stage as the pipeline's model, a rung below the job's own pick. A
// check, a person step and an unreadable id carry none.
func TestAPipelineStepPinsTheModelItRunsOn(t *testing.T) {
	const text = `pipeline:
  issue: [plan, write, test]
steps:
  plan:
    prompt: plan it
    model: anthropic/claude-sonnet-4.5
  write:
    prompt: write it
  test:
    kind: check
    prompt: go test ./...
    model: some/model
`
	f, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if f.Steps["plan"].Model != "anthropic/claude-sonnet-4.5" {
		t.Fatalf("plan = %+v", f.Steps["plan"])
	}
	if len(f.Problems) != 1 || f.Problems[0].Where != "steps.test.model" {
		t.Fatalf("a check runs no model, and the file must say so: %+v", f.Problems)
	}
	stages := map[string]factory.Stage{}
	for _, st := range f.Recipe().For(factory.KindIssue) {
		stages[st.Name] = st
	}
	if stages["plan"].PipelineModel != "anthropic/claude-sonnet-4.5" || stages["write"].PipelineModel != "" || stages["test"].PipelineModel != "" {
		t.Fatalf("stages = %+v", stages)
	}
	data, err := Encode(f)
	if err != nil || !strings.Contains(string(data), "model: anthropic/claude-sonnet-4.5") {
		t.Fatalf("%v\n%s", err, data)
	}
	if back, _ := Parse(string(data)); back.Steps["plan"].Model != "anthropic/claude-sonnet-4.5" {
		t.Fatalf("%+v", back.Steps["plan"])
	}
	if !RuntimeKeysIn("pipeline:\n  issue: [plan]\nsteps:\n  plan:\n    prompt: x\n    model: a/b\n") {
		t.Fatal("model is a key an older reader would drop")
	}
	odd, _ := Parse("pipeline:\n  issue: [plan]\nsteps:\n  plan:\n    prompt: x\n    model: two words\n")
	if len(odd.Problems) == 0 || odd.Steps["plan"].Model != "" {
		t.Fatalf("an unreadable model id: %+v %+v", odd.Problems, odd.Steps["plan"])
	}

	// The job's own pick beats the file's; the file's beats every default.
	d := factory.ModelDefaults{Factory: "f/default", Runner: factory.RunnerModels{Launch: "r/launch"}}
	if c := factory.StepModel(stages["plan"], factory.Item{}, d); c.Model != "anthropic/claude-sonnet-4.5" || c.From != factory.ModelFromPipeline {
		t.Fatalf("pipeline rung = %+v", c)
	}
	if c := factory.StepModel(stages["plan"], factory.Item{Model: "j/pick"}, d); c.From != factory.ModelFromJob {
		t.Fatalf("the job's pick must win: %+v", c)
	}
}

// A PERSON SETS A CHAT STEP'S MODEL IN AN EDIT, and clears it with "". A check
// runs no model and an id with a space is not one.
func TestAnEditSetsAChatStepsModel(t *testing.T) {
	got := mustApply(t, editBase, EditOp{Op: OpSetStep, Name: "plan", Model: s("anthropic/claude-sonnet-4.5")})
	if !strings.Contains(got.Text, "model: anthropic/claude-sonnet-4.5") {
		t.Fatalf("%s", got.Text)
	}
	if len(got.Steps) != 1 || got.Steps[0].After.Model != "anthropic/claude-sonnet-4.5" || len(got.Steps[0].Fields) != 1 || got.Steps[0].Fields[0] != "model" {
		t.Fatalf("%+v", got.Steps)
	}
	cleared := mustApply(t, got.Text, EditOp{Op: OpSetStep, Name: "plan", Model: s("")})
	if strings.Contains(cleared.Text, "model:") {
		t.Fatalf("%s", cleared.Text)
	}
	if e := refusal(t, editBase, EditOp{Op: OpSetStep, Name: "plan", Model: s("two words")}); e.Code != EditBadValue {
		t.Fatalf("%+v", e)
	}
	withCheck := strings.Replace(editBase, "  lint-pass:\n    prompt: run the linter\n", "  lint-pass:\n    kind: check\n    prompt: make lint\n", 1)
	if e := refusal(t, withCheck, EditOp{Op: OpSetStep, Name: "lint-pass", Model: s("a/b")}); e.Code != EditBadValue {
		t.Fatalf("%+v", e)
	}
}
