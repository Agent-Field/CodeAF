package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// The draft is reviewable only while its own run waits on Go; after that the
// same run is history.
func TestOrderRunDraftIsReviewableOnlyWhileItsRunWaits(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	o := factory.WorkstreamOrder{ID: "or_1", Title: "Morning brief", Does: "Summarize the inbox", Runs: 3}
	task := factory.WorkstreamTask{WS: "ws_1", ID: "tk_1", Rev: 2, Title: o.Title, Request: o.Does, State: factory.TaskNeeds,
		Owner:    factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"},
		DoneBy:   factory.TaskDoneBy{Kind: factory.TaskByAfi},
		CameFrom: factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: o.ID, Run: 3}, Ask: orderRunAsk(o, now)}
	got := orderRunDraftOf(task, o.Title, factory.TaskActor{}, factory.Standin{}, now)
	if !got.Reviewable || got.Ask != "order:3" || got.Run != 3 || got.Words != "Morning brief\n\nSummarize the inbox" || got.TaskRev != 2 {
		t.Fatalf("pending draft = %+v", got)
	}
	if got.MayGo {
		t.Errorf("an actor who may not answer may not Go")
	}
	task.State, task.Ask = factory.TaskRunning, nil
	if got := orderRunDraftOf(task, o.Title, factory.TaskActor{}, factory.Standin{}, now); got.Reviewable || got.Ask != "" || got.State != factory.TaskRunning {
		t.Errorf("a started run is history, not a draft: %+v", got)
	}
}
