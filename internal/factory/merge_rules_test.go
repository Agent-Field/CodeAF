package factory

import "testing"

// Legacy rules still parse and match their original inputs. Matches confer
// no authority to merge, even if the pipeline was pinned before the update.
func TestMergeGateNeverLetsANamedRuleAuthorizeAMerge(t *testing.T) {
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

	if rule, ok := matchingMergeRule(docs(), rules); !ok || rule.Name != "docs merge by itself" {
		t.Fatal("docs rule did not match")
	}
	if v := MergeGate(docs(), MergeAsk{Auto: true}); v.OK || v.Why != MergeReviewRequired {
		t.Fatalf("docs rule merged: %+v", v)
	}
	small := docs()
	small.Labels = []string{"size:S"}
	if v, ok := matchingMergeRule(small, rules); !ok || v.Name != "small and green" {
		t.Fatalf("the first rule that holds names it: %+v", v)
	}

	code := docs()
	code.PullRequest.Files = append(code.PullRequest.Files, ChangedFile{Path: "billing/charge.go", Status: "modified"})
	if v, ok := matchingMergeRule(code, rules); ok {
		t.Fatalf("a code change matched a docs rule: %+v", v)
	}
	if v := MergeGate(code, MergeAsk{By: "jm"}); !v.OK || v.RuleName != "" {
		t.Fatalf("a person's merge is not a rule's: %+v", v)
	}

	stale := docs()
	stale.PullRequest.FilesHead = "2222222222222222222222222222222222222222"
	if v, ok := matchingMergeRule(stale, rules); ok {
		t.Fatalf("files read for another head matched: %+v", v)
	}

	cut := docs()
	cut.PullRequest.FilesTotal = 40
	if v, ok := matchingMergeRule(cut, rules); ok {
		t.Fatalf("a file list cut short matched: %+v", v)
	}

	red := docs()
	red.PullRequest.Checks = PRChecks{Passed: 2, Failed: 1}
	if v := MergeGate(red, MergeAsk{Auto: true}); v.OK {
		t.Fatalf("a rule let a failing check through: %+v", v)
	}

	plain := mergeable()
	if v := MergeGate(plain, MergeAsk{Auto: true}); v.OK || v.Why != MergeReviewRequired {
		t.Fatalf("auto-merge without rules: %+v", v)
	}
}
