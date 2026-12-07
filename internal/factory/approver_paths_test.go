package factory_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// withPRFiles gives a job a pull request whose file list is about its head.
func withPRFiles(it factory.Item, paths ...string) factory.Item {
	files := make([]factory.ChangedFile, 0, len(paths))
	for _, p := range paths {
		files = append(files, factory.ChangedFile{Path: p})
	}
	it.PullRequest = &factory.PullRequest{HeadSHA: "abc", FilesHead: "abc", Files: files}
	return it
}

// A PER-PATH APPROVER names who an approval waits on when the job's files
// touch its path; the most specific path wins and the step's who is the
// default.
func TestAnApprovalWaitsOnTheMostSpecificPathApprover(t *testing.T) {
	gate := factory.Stage{Name: factory.ApproveName, Kind: factory.StageGate, On: true, Who: "@lead", WhoPaths: []factory.PathApprover{
		{Path: "docs/", Who: "@writer"},
		{Path: "internal/", Who: "@eng"},
		{Path: "internal/billing/**", Who: "@billing"},
	}}
	job := waitingAt("@lead", "@sam")
	for name, tc := range map[string]struct {
		files []string
		want  string
	}{
		"no files known":           {nil, "@lead"},
		"untouched paths":          {[]string{"README.md"}, "@lead"},
		"one path":                 {[]string{"docs/a.md"}, "@writer"},
		"broader path":             {[]string{"internal/x/y.go"}, "@eng"},
		"most specific of two":     {[]string{"internal/x/y.go", "internal/billing/pay.go"}, "@billing"},
		"most specific, any order": {[]string{"internal/billing/pay.go", "docs/a.md"}, "@billing"},
	} {
		it := job
		if tc.files != nil {
			it = withPRFiles(job, tc.files...)
		}
		if got := factory.StageApprover(it, gate); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// A file list about an older head is not the change: the default applies.
	stale := withPRFiles(job, "docs/a.md")
	stale.PullRequest.HeadSHA = "def"
	if got := factory.StageApprover(stale, gate); got != "@lead" {
		t.Fatalf("stale files: %q", got)
	}
}

// The job's wait reads the resolved approver, and who may answer is the same
// rule a who has: the named person, not the job's person.
func TestWaitingApproverResolvesPerPathApprovers(t *testing.T) {
	it := withPRFiles(waitingAt("", "@sam"), "docs/a.md")
	it.Stages[1].WhoPaths = []factory.PathApprover{{Path: "docs/", Who: "@writer"}}
	if got := factory.WaitingApprover(it); got != "@writer" {
		t.Fatalf("waiting on %q", got)
	}
	if factory.MayApprove(it, "@sam", false) {
		t.Fatal("the job's person answered an approval named for someone else")
	}
	if !factory.MayApprove(it, "@writer", false) {
		t.Fatal("the path's approver could not answer")
	}
}

// A WAIT NAMES THE PATH ITS APPROVER WAS MATCHED BY, so the desk says "waiting
// on @writer for docs/" without matching paths again; the step's own who
// matches no path and names none.
func TestWaitingApproverPathNamesTheMatchedRule(t *testing.T) {
	it := withPRFiles(waitingAt("@lead", "@sam"), "docs/a.md", "internal/billing/pay.go")
	it.Stages[1].WhoPaths = []factory.PathApprover{{Path: "docs/", Who: "@writer"}, {Path: "internal/billing/**", Who: "@billing"}}
	if who, path := factory.WaitingApproverPath(it); who != "@billing" || path != "internal/billing/**" {
		t.Fatalf("waiting on %q for %q", who, path)
	}
	untouched := withPRFiles(waitingAt("@lead", "@sam"), "README.md")
	untouched.Stages[1].WhoPaths = it.Stages[1].WhoPaths
	if who, path := factory.WaitingApproverPath(untouched); who != "@lead" || path != "" {
		t.Fatalf("default: waiting on %q for %q", who, path)
	}
}
