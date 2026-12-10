package api_test

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

func TestStalledQueueNeedsItsPerson(t *testing.T) {
	it := factory.Item{ID: 1, Kind: factory.KindIssue, Repo: "acme/api", State: factory.StateQueued, Assignee: "sam", Stream: &factory.Stream{Started: time.Now()}, Stall: &factory.Stall{Kind: factory.StallRunner, Words: "No computer picked this job up in time.", GaveUp: true}}
	it.Stall.Wait = factory.StallWaitKey(it)
	factory.SettleWait(factory.Item{}, &it, time.Now())
	q := api.FromSnapshot(factory.Snapshot{Items: []factory.Item{it}}, "sam")
	if it.Wait.Who != factory.WaitYou || q.Jobs[0].State != api.StateNeedsYou || q.Jobs[0].StatePresentation.Kind != api.StateNeedsYou || q.Jobs[0].NeedsYou == nil || len(q.NeedsYou) != 1 || q.Capacity.Queued != 0 || len(lease.QueuePositions([]factory.Item{it})) != 0 {
		t.Fatalf("person's stall still queued: wait=%+v job=%+v groups=%+v", it.Wait, q.Jobs[0], q.NeedsYou)
	}
	it.Stall = nil
	if got := api.FromItem(it); got.State != api.StateQueued {
		t.Fatalf("cleared stall stays in %s", got.State)
	}
}
