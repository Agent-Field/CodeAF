package pipeline

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// PER-PATH APPROVERS ARE A FILE KEY on a person step: read, written, compiled
// to the runner's stage, and a runtime key an older reader would drop.
func TestAPersonStepNamesPerPathApprovers(t *testing.T) {
	const text = `pipeline:
  issue: [plan, approve, write]
steps:
  approve:
    who: "@lead"
    who_paths:
      - path: docs/
        who: "@Writer"
      - path: internal/billing/**
        who: operator
  plan:
    prompt: plan it
  write:
    prompt: write it
`
	f, err := Parse(text)
	if err != nil || len(f.Problems) > 0 {
		t.Fatalf("%v %v", err, f.Problems)
	}
	want := []factory.PathApprover{{Path: "docs/", Who: "@writer"}, {Path: "internal/billing/**", Who: "operator"}}
	var stage factory.Stage
	for _, st := range f.Recipe().For(factory.KindIssue) {
		if st.Name == factory.ApproveName {
			stage = st
		}
	}
	if stage.Who != "@lead" || len(stage.WhoPaths) != 2 || stage.WhoPaths[0] != want[0] || stage.WhoPaths[1] != want[1] {
		t.Fatalf("%+v", stage)
	}
	data, err := Encode(f)
	if err != nil || !strings.Contains(string(data), "who_paths:") {
		t.Fatalf("%v\n%s", err, data)
	}
	if back, _ := Parse(string(data)); len(back.Steps["approve"].WhoPaths) != 2 || back.Steps["approve"].WhoPaths[1] != want[1] {
		t.Fatalf("%+v", back.Steps["approve"])
	}
	if !RuntimeKeysIn("pipeline:\n  issue: [approve]\nsteps:\n  approve:\n    who_paths:\n      - path: docs/\n        who: \"@w\"\n") {
		t.Fatal("who_paths is a key an older reader would drop")
	}
	for name, bad := range map[string]string{
		"on a chat":     "pipeline:\n  issue: [plan]\nsteps:\n  plan:\n    prompt: x\n    who_paths:\n      - path: docs/\n        who: \"@w\"\n",
		"a bad who":     "pipeline:\n  issue: [approve]\nsteps:\n  approve:\n    who_paths:\n      - path: docs/\n        who: everyone\n",
		"no path":       "pipeline:\n  issue: [approve]\nsteps:\n  approve:\n    who_paths:\n      - who: \"@w\"\n",
		"a dotdot path": "pipeline:\n  issue: [approve]\nsteps:\n  approve:\n    who_paths:\n      - path: ../x\n        who: \"@w\"\n",
		"a duplicate":   "pipeline:\n  issue: [approve]\nsteps:\n  approve:\n    who_paths:\n      - path: docs/\n        who: \"@w\"\n      - path: docs/\n        who: \"@v\"\n",
	} {
		if g, _ := Parse(bad); len(g.Problems) == 0 {
			t.Errorf("%s: no problem", name)
		}
	}
}

// set_approver WITH A PATH sets or removes that path's approver and leaves the
// step's default who alone.
func TestSetApproverWithAPathSetsAPerPathApprover(t *testing.T) {
	got := mustApply(t, editBase, EditOp{Op: OpSetApprover, Name: "approve", Path: s("docs/"), Who: s("@Writer")})
	back := reread(t, got.Text)
	if st := back.Steps["approve"]; st.Who != "" || len(st.WhoPaths) != 1 || st.WhoPaths[0] != (factory.PathApprover{Path: "docs/", Who: "@writer"}) {
		t.Fatalf("%+v", st)
	}
	moved := mustApply(t, got.Text, EditOp{Op: OpSetApprover, Name: "approve", Path: s("docs/"), Who: s("operator")})
	if st := reread(t, moved.Text).Steps["approve"]; len(st.WhoPaths) != 1 || st.WhoPaths[0].Who != "operator" {
		t.Fatalf("%+v", st)
	}
	off := mustApply(t, moved.Text, EditOp{Op: OpSetApprover, Name: "approve", Path: s("docs/")})
	if strings.Contains(off.Text, "who_paths") {
		t.Fatal(off.Text)
	}
	for name, op := range map[string]EditOp{
		"a chat":           {Op: OpSetApprover, Name: "write", Path: s("docs/"), Who: s("@w")},
		"a bad word":       {Op: OpSetApprover, Name: "approve", Path: s("docs/"), Who: s("everyone")},
		"no such path":     {Op: OpSetApprover, Name: "approve", Path: s("docs/")},
		"an empty path":    {Op: OpSetApprover, Name: "approve", Path: s(""), Who: s("@w")},
		"a dotdot path":    {Op: OpSetApprover, Name: "approve", Path: s("../x"), Who: s("@w")},
		"path on set_step": {Op: OpSetStep, Name: "write", Prompt: s("x"), Path: s("docs/")},
	} {
		if _, err := ApplyEdits(editBase, []EditOp{op}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// add_step OF KIND GATE takes a path: its who is that path's approver.
func TestAddGateWithAPathNamesAPerPathApprover(t *testing.T) {
	got := mustApply(t, editBase, EditOp{Op: OpAddStep, Pipeline: "issue", Name: "sec-review", After: s("test"),
		Kind: s("gate"), Prompt: s("read the auth changes"), Who: s("@Sec"), Path: s("internal/auth/")})
	st := reread(t, got.Text).Steps["sec-review"]
	if st.Kind != "gate" || st.Who != "" || len(st.WhoPaths) != 1 || st.WhoPaths[0] != (factory.PathApprover{Path: "internal/auth/", Who: "@sec"}) {
		t.Fatalf("%+v", st)
	}
	for name, op := range map[string]EditOp{
		"a chat with a path": {Op: OpAddStep, Pipeline: "issue", Name: "x", After: s("test"), Prompt: s("x"), Path: s("docs/")},
		"a path with no who": {Op: OpAddStep, Pipeline: "issue", Name: "x", After: s("test"), Kind: s("gate"), Prompt: s("x"), Path: s("docs/")},
	} {
		if _, err := ApplyEdits(editBase, []EditOp{op}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
