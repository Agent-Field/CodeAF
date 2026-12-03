package run

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A JOB STAMPED WITH ITS REPOSITORY'S BRANCH PREFIX BRANCHES FROM IT: the
// prefix the operator set wins over the person's handle and factory/, and a
// job with none keeps today's branch.
func TestAJobsBranchPrefixStartsItsNewBranch(t *testing.T) {
	w := NewWorkdirs(t.TempDir(), ExecGit{})
	w.Prefix = func(factory.Item) string { return "sam" }
	it := wdItem()
	if b := w.Branch(it); b != "sam/1-total-double-counts" {
		t.Fatalf("without a prefix the branch is %q, want the person's", b)
	}
	it.BranchPrefix = "fx/"
	if b := w.Branch(it); b != "fx/1-total-double-counts" {
		t.Fatalf("with prefix fx/ the branch is %q", b)
	}
	w.Prefix = nil
	if b := w.Branch(it); b != "fx/1-total-double-counts" {
		t.Fatalf("with prefix fx/ and no person the branch is %q", b)
	}
}

// A JOB THAT ALREADY HAS A BRANCH KEEPS IT when a prefix is stamped later.
func TestAJobsRecordedBranchOutlivesAPrefix(t *testing.T) {
	w := NewWorkdirs(t.TempDir(), ExecGit{})
	it := wdItem()
	it.BranchPrefix = "fx/"
	it.Stream = &factory.Stream{Log: []factory.LogLine{{Text: "branch: sam/1-total-double-counts"}}}
	if b := w.Branch(it); b != "sam/1-total-double-counts" {
		t.Fatalf("the recorded branch became %q", b)
	}
}
