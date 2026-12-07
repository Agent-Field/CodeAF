package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
)

func TestTeamOrderRunsListNewestRunsOfTheTeamsOrdersOnly(t *testing.T) {
	ws := factory.OrgWorkstream{ID: "ws_a", Name: "Pantry"}
	orders := []factory.WorkstreamOrder{{ID: "or_1", WS: "ws_a", Title: "Weekly status", Every: "0 9 * * 1"}}
	tasks := []factory.WorkstreamTask{
		{ID: "t1", WS: "ws_a", Title: "Weekly status #1", State: factory.TaskDone, CreatedAt: "2026-11-02T09:00:00Z", DoneAt: "2026-11-02T09:05:00Z",
			CameFrom: factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: "or_1", Run: 1}},
		{ID: "t2", WS: "ws_a", Title: "Weekly status #2", State: factory.TaskNeeds, CreatedAt: "2026-11-09T09:00:00Z",
			CameFrom: factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: "or_1", Run: 2}},
		{ID: "t3", WS: "ws_a", Title: "Hand-made", CreatedAt: "2026-11-10T09:00:00Z"},
		{ID: "t4", WS: "ws_a", Title: "Order gone", CreatedAt: "2026-11-11T09:00:00Z",
			CameFrom: factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: "or_gone", Run: 1}},
		{ID: "t5", WS: "ws_a", Title: "Hidden run", CreatedAt: "2026-11-12T09:00:00Z",
			CameFrom: factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: "or_1", Run: 3}},
	}
	runs := teamOrderRunRows(ws, orders, tasks, map[string]bool{"t5": true})
	if len(runs) != 2 {
		t.Fatalf("runs = %+v", runs)
	}
	got := sortTeamOrderRuns(runs, 1)
	if len(got) != 1 || got[0].Task != "t2" || got[0].Run != 2 || got[0].OrderTitle != "Weekly status" || got[0].WSName != "Pantry" {
		t.Fatalf("newest run = %+v", got)
	}
}

func TestTeamOrderRunsReadOnlyByTeamMembersAndOperator(t *testing.T) {
	member := Viewer{Handle: "abir", Teams: map[string]bool{"tm_a": true}}
	if !mayReadTeamOrderRuns(member, "tm_a") {
		t.Fatal("a member could not read the team's order runs")
	}
	if mayReadTeamOrderRuns(member, "tm_b") {
		t.Fatal("someone outside the team read its order runs")
	}
	if !mayReadTeamOrderRuns(Viewer{Handle: "op", Operator: true}, "tm_b") {
		t.Fatal("the operator could not read a team's order runs")
	}
	agent := Viewer{Handle: "abir", Teams: map[string]bool{"tm_a": true}, Agent: &acl.Agent{}}
	if mayReadTeamOrderRuns(agent, "tm_a") {
		t.Fatal("an agent call read the team's order runs")
	}
}
