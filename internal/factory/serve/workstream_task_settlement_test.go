package serve

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestFailedRunSettlesTaskAfterStarterLosesEditAccess(t *testing.T) {
	o, path := taskOrg(t, "edit")
	started, finish := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	o.serverMode(t, func(runCtx context.Context, _ AgentTurn) (AgentTurnEnd, error) {
		close(started)
		select {
		case <-finish:
		case <-runCtx.Done():
		case <-ctx.Done():
		}
		return AgentTurnEnd{}, errors.New("the model could not finish")
	})
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Find the release notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "abir", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]string{"state": "running"}, 200, nil)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("task did not start")
	}
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	close(finish)
	o.settle()

	detail := o.one(t, path, task.ID)
	if detail.State != factory.TaskFailed || !strings.Contains(detail.StateReason, "the model could not finish") {
		t.Fatalf("finished task detail = %s (%q)", detail.State, detail.StateReason)
	}
	var overview api.WorkOverview
	o.do(t, "santosh", "GET", path+"/overview", -1, nil, 200, &overview)
	var home api.WorkHome
	o.do(t, "santosh", "GET", "/v1/work", -1, nil, 200, &home)
	for label, list := range map[string][]factory.WorkstreamTask{
		"project list": o.tasks(t, "santosh", path), "project overview": overview.Tasks, "Work home": home.Tasks,
	} {
		got, found := findTask(list, task.ID)
		if !found || got.State != detail.State || got.Rev != detail.Rev || got.Run != nil {
			t.Errorf("%s disagrees with failed detail: %+v", label, got)
		}
	}
	o.do(t, "abir", "PATCH", path+"/tasks/"+task.ID, detail.Rev, map[string]string{"state": "done"}, 403, nil)
}
