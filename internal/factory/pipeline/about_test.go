package pipeline_test

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
)

// A PIPELINE SAYS WHAT IT IS FOR IN ONE LINE: `about:` maps a pipeline the
// file names to one line, the choice that pipeline resolves to carries it, a
// file or a library keeps it when written back, and a rename carries it. An
// about for a pipeline the file does not name, or one longer than a line, is a
// problem the file reports.
func TestAPipelineCarriesItsOneLineAbout(t *testing.T) {
	text := "pipeline:\n  docs: [plan, write]\nabout:\n  docs: Writes and checks the docs only\n"
	f, err := pipeline.Parse(text)
	if err != nil || len(f.Problems) != 0 {
		t.Fatalf("parse = %v %+v", err, f.Problems)
	}
	res, ok := f.Resolve("docs")
	if !ok || res.About != "Writes and checks the docs only" {
		t.Fatalf("resolved = %+v", res)
	}
	out, err := pipeline.Encode(f)
	if err != nil || !strings.Contains(string(out), "Writes and checks the docs only") {
		t.Fatalf("encode = %s %v", out, err)
	}
	if _, refused := pipeline.CheckLibrary(text); refused != "" {
		t.Fatalf("library refused about: %s", refused)
	}
	lib, err := pipeline.ParseLibrary(text)
	if err != nil {
		t.Fatal(err)
	}
	for _, res := range pipeline.WithLibrary(pipeline.File{}, lib).Pipelines() {
		if res.Name == "docs" && res.About != "Writes and checks the docs only" {
			t.Fatalf("library choice = %+v", res)
		}
	}
	renamed, err := pipeline.ApplyEdits(text, []pipeline.EditOp{{Op: pipeline.OpRenamePipeline, Name: "docs", To: "guides"}})
	if err != nil {
		t.Fatal(err)
	}
	g, _ := pipeline.Parse(renamed.Text)
	if res, ok := g.Resolve("guides"); !ok || res.About != "Writes and checks the docs only" || len(g.Problems) != 0 {
		t.Fatalf("after rename = %+v %+v\n%s", res, g.Problems, renamed.Text)
	}
	for _, bad := range []string{
		"pipeline:\n  docs: [plan, write]\nabout:\n  ops: Runs the ops\n",
		"pipeline:\n  docs: [plan, write]\nabout:\n  docs: \"one\\ntwo\"\n",
		"pipeline:\n  docs: [plan, write]\nabout:\n  docs: " + strings.Repeat("x", pipeline.AboutMax+1) + "\n",
	} {
		if f, _ := pipeline.Parse(bad); len(f.Problems) == 0 {
			t.Fatalf("no problem for %q", bad)
		}
	}
}
