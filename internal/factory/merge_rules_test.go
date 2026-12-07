package factory

import "testing"

// A NAMED MERGE RULE ONLY NARROWS AUTO-MERGE. With rules, an automatic merge
// still needs every fact auto-merge needs, and also one rule whose conditions
// all hold; the first such rule names the merge ("rule: docs merge by
// itself"). With none matching it waits for a person, who may still press
// Merge. Unknown facts (no size, files not read for this head) match nothing.
func TestMergeGateNamesTheRuleThatLetsAutoMergeThrough(t *testing.T) {
	rules := []MergeRule{
		{Name: "small and green", MaxSize: "s"},
		{Name: "docs merge by itself", Paths: []string{"docs/"}},
	}
	docs := func() Item {
		it := mergeable()
		it.MergePolicy = &MergePolicy{Auto: true, Rules: rules}
		it.PullRequest.Files = []ChangedFile{{Path: "docs/setup.md", Status: "modified"}}
		it.PullRequest.FilesHead = mergeHead
		return it
	}

	v := MergeGate(docs(), MergeAsk{Auto: true})
	if !v.OK || v.RuleName != "docs merge by itself" || v.Rule != "rule: docs merge by itself" {
		t.Fatalf("docs only: %+v", v)
	}

	small := docs()
	small.Labels = []string{"size:S"}
	if v := MergeGate(small, MergeAsk{Auto: true}); !v.OK || v.RuleName != "small and green" {
		t.Fatalf("the first rule that holds names it: %+v", v)
	}

	code := docs()
	code.PullRequest.Files = append(code.PullRequest.Files, ChangedFile{Path: "billing/charge.go", Status: "modified"})
	if v := MergeGate(code, MergeAsk{Auto: true}); v.OK || v.Why != "no merge rule matches this pull request" {
		t.Fatalf("a code change matched a docs rule: %+v", v)
	}
	if v := MergeGate(code, MergeAsk{By: "jm"}); !v.OK || v.RuleName != "" {
		t.Fatalf("a person's merge is not a rule's: %+v", v)
	}

	stale := docs()
	stale.PullRequest.FilesHead = "2222222222222222222222222222222222222222"
	if v := MergeGate(stale, MergeAsk{Auto: true}); v.OK {
		t.Fatalf("files read for another head matched: %+v", v)
	}

	cut := docs()
	cut.PullRequest.FilesTotal = 40
	if v := MergeGate(cut, MergeAsk{Auto: true}); v.OK {
		t.Fatalf("a file list cut short matched: %+v", v)
	}

	red := docs()
	red.PullRequest.Checks = PRChecks{Passed: 2, Failed: 1}
	if v := MergeGate(red, MergeAsk{Auto: true}); v.OK {
		t.Fatalf("a rule let a failing check through: %+v", v)
	}

	plain := mergeable()
	if v := MergeGate(plain, MergeAsk{Auto: true}); !v.OK || v.RuleName != "" || v.Rule != "auto-merge is on in this job's pipeline" {
		t.Fatalf("auto-merge without rules: %+v", v)
	}
}
