package triage_test

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/triage"
)

// An item's read is a model call for that item: it names the item's job, so
// the organization's door books it to the job before the job's first step.
func TestAnItemsReadNamesItsJob(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	row, err := st.Create(factory.Item{Repo: "acme/api", Product: "acme", Num: 1, Kind: factory.KindIssue, Origin: factory.OriginForge, Title: "t", State: factory.StateNew})
	if err != nil {
		t.Fatal(err)
	}
	named := 0
	call := func(ctx context.Context, _ string) (string, error) {
		named = jobctx.Of(ctx)
		return `{"read":"Fix the issue"}`, nil
	}
	triage.ReadThese(context.Background(), st, call, []int{row.ID}, triage.Options{})
	if named != row.ID {
		t.Fatalf("the read named job %d, want %d", named, row.ID)
	}
}
