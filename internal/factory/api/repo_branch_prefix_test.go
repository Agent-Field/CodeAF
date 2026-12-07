package api_test

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// THE RUNNER THAT PULLS A JOB IS TOLD HOW ITS BRANCH STARTS, and reads it
// back onto the job it runs; a reader's job does not carry it.
func TestOnlyThePullCarriesTheJobsBranchPrefix(t *testing.T) {
	it := factory.Item{ID: 3, Repo: "acme/web", Num: 3, BranchPrefix: "fx/"}
	pulled := api.WorkerJob(it)
	if pulled.BranchPrefix != "fx/" {
		t.Fatalf("the pull carries %q", pulled.BranchPrefix)
	}
	if got := api.ToItem(pulled).BranchPrefix; got != "fx/" {
		t.Fatalf("the runner's job reads %q", got)
	}
	if got := api.FromItem(it).BranchPrefix; got != "" {
		t.Fatalf("a reader's job carries %q", got)
	}
}
