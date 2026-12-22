package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// AFI'S TODAY ASIDE, READ WITHOUT A MODEL: the signed-in person's tasks in
// the workstreams they are in, counted by where they stand today, with
// today's standing-order runs and what is running now.
func TestAfiGlanceCountsTheViewersDay(t *testing.T) {
	o, path := taskOrg(t, "edit")
	mine := o.task(t, "abir", path, api.TaskCreate{Title: "Write notes", Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"}, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}})
	o.task(t, "abir", path, api.TaskCreate{Title: "Plan", Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"}, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}})
	o.task(t, "santosh", path, api.TaskCreate{Title: "Santosh's", Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh"}, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	o.do(t, "abir", "PATCH", path+"/tasks/"+mine.ID, mine.Rev, map[string]any{"state": "done"}, 200, nil)

	var g api.AfiGlance
	o.do(t, "abir", "GET", "/v1/afi/glance?timezone=UTC", -1, nil, 200, &g)
	if g.Date == "" || g.Timezone != "UTC" || g.Counts.FinishedToday != 1 || g.Counts.UpNext != 1 || g.Counts.NeedsYou != 0 || g.Counts.Running != 0 {
		t.Fatalf("abir's glance = %+v", g)
	}
	o.do(t, "mia", "GET", "/v1/afi/glance?timezone=UTC", -1, nil, 200, &g)
	if g.Counts != (api.AfiGlanceCounts{}) || len(g.Running) != 0 || len(g.OrderRuns) != 0 {
		t.Fatalf("someone outside the workstream reads its tasks: %+v", g)
	}
	o.do(t, "abir", "GET", "/v1/afi/glance", -1, nil, 422, nil)
	o.do(t, "abir", "GET", "/v1/afi/glance?timezone=Nowhere/City", -1, nil, 422, nil)
}

func TestAfiGlanceSortsEachTaskIntoItsPlace(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 1, 15, 0, 0, 0, loc)
	today, yesterday := "2026-12-01T09:00:00Z", "2026-11-30T09:00:00Z"
	me := factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"}
	spend := 0.42
	tasks := []factory.WorkstreamTask{
		{ID: "t1", WS: "ws", Title: "Asks me", State: factory.TaskNeeds, Owner: me, UpdatedAt: today},
		{ID: "t2", WS: "ws", Title: "Shared ask", State: factory.TaskNeeds, Owner: factory.TaskOwner{Kind: factory.TaskOwnerEveryone}, UpdatedAt: today},
		{ID: "t3", WS: "ws", Title: "Building", State: factory.TaskRunning, Owner: me, Step: "test", SpendUSD: &spend, UpdatedAt: today},
		{ID: "t3b", WS: "ws", Title: "Afi working", State: factory.TaskRunning, Owner: me, UpdatedAt: yesterday,
			Run: &factory.TaskRunNow{Live: true, Since: today, Now: "read the workstream", Steps: 3, USD: 0.2}},
		{ID: "t4", WS: "ws", Title: "Broke today", State: factory.TaskFailed, Owner: me, UpdatedAt: today},
		{ID: "t5", WS: "ws", Title: "Broke yesterday", State: factory.TaskInterrupted, Owner: me, UpdatedAt: yesterday},
		{ID: "t6", WS: "ws", Title: "Done yesterday", State: factory.TaskDone, Owner: me, DoneAt: yesterday},
		{ID: "t7", WS: "ws", Title: "Someone else's", State: factory.TaskRunning, Owner: factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "mia"}, UpdatedAt: today},
		{ID: "t8", WS: "ws", Title: "Morning brief", State: factory.TaskDone, Owner: factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "mia"}, DoneAt: today, CreatedAt: today,
			CameFrom: factory.TaskCameFrom{Kind: "order", OrderID: "or_1", Run: 3}},
		{ID: "t9", WS: "ws", Title: "Old brief", State: factory.TaskDone, CreatedAt: yesterday, CameFrom: factory.TaskCameFrom{Kind: "order", OrderID: "or_1", Run: 2}},
	}
	orders := map[orderKey]string{{"ws", "or_1"}: "Morning brief"}
	g := afiGlanceOf("abir", now, loc, tasks, orders)
	want := api.AfiGlanceCounts{NeedsYou: 2, Running: 2, DidntFinishToday: 1}
	if g.Date != "2026-12-01" || g.Counts != want {
		t.Fatalf("counts = %+v, want %+v", g.Counts, want)
	}
	if len(g.Running) != 2 || g.Running[0].ID != "t3" || g.Running[0].Step != "test" || g.Running[0].SpendUSD == nil || *g.Running[0].SpendUSD != spend {
		t.Fatalf("running = %+v", g.Running)
	}
	if r := g.Running[1]; r.ID != "t3b" || r.Run == nil || r.Run.Now != "read the workstream" || r.Run.Steps != 3 || r.Run.USD != 0.2 {
		t.Fatalf("an Afi run's facts are missing: %+v", r)
	}
	if len(g.OrderRuns) != 1 || g.OrderRuns[0].Task != "t8" || g.OrderRuns[0].Order != "or_1" || g.OrderRuns[0].OrderTitle != "Morning brief" ||
		g.OrderRuns[0].Run != 3 || g.OrderRuns[0].State != factory.TaskDone {
		t.Fatalf("order runs = %+v", g.OrderRuns)
	}
}

// A DELETED AUTOMATION LEAVES TODAY'S ASIDE (owner, Round 3): its run made
// today is not one of the day's order runs, so the aside neither counts it nor
// lists it under its raw id. The task itself is untouched.
func TestAfiGlanceListsNoRunOfADeletedOrder(t *testing.T) {
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	today := "2026-12-04T09:00:00Z"
	tasks := []factory.WorkstreamTask{
		{ID: "t1", WS: "ws", Title: "Brief", State: factory.TaskDone, DoneAt: today, CreatedAt: today, CameFrom: factory.TaskCameFrom{Kind: "order", OrderID: "or_kept", Run: 1}},
		{ID: "t2", WS: "ws", Title: "Gone", State: factory.TaskDone, DoneAt: today, CreatedAt: today, CameFrom: factory.TaskCameFrom{Kind: "order", OrderID: "or_01M90V79JVAZMKBMEZA1A8K1WT", Run: 1}},
	}
	g := afiGlanceOf("abir", now, time.UTC, tasks, map[orderKey]string{{"ws", "or_kept"}: "Morning brief"})
	if len(g.OrderRuns) != 1 || g.OrderRuns[0].Order != "or_kept" || g.OrderRuns[0].OrderTitle != "Morning brief" {
		t.Fatalf("order runs = %+v, want only the kept order's run", g.OrderRuns)
	}
}

// The aside lists what didn't finish today with its step, groups what needs
// the person by project, names the person, and words the day without a
// model: how full it is and whether it is on track.
func TestAfiGlanceListsDidntFinishAndWordsTheDay(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 1, 15, 0, 0, 0, loc)
	today := "2026-12-01T09:00:00Z"
	me := factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"}
	tasks := []factory.WorkstreamTask{
		{ID: "n1", WS: "launch", Title: "Ask 1", State: factory.TaskNeeds, Owner: me, UpdatedAt: today},
		{ID: "n2", WS: "launch", Title: "Ask 2", State: factory.TaskNeeds, Owner: me, UpdatedAt: today},
		{ID: "n3", WS: "billing", Title: "Ask 3", State: factory.TaskNeeds, Owner: me, UpdatedAt: today},
		{ID: "f1", WS: "launch", Title: "Formats", State: factory.TaskFailed, Owner: me, Step: "2 of 3 formats", UpdatedAt: today},
		{ID: "d1", WS: "launch", Title: "Done", State: factory.TaskDone, Owner: me, DoneAt: today},
		{ID: "d2", WS: "launch", Title: "Done", State: factory.TaskDone, Owner: me, DoneAt: today},
		{ID: "d3", WS: "launch", Title: "Done", State: factory.TaskDone, Owner: me, DoneAt: today},
		{ID: "d4", WS: "launch", Title: "Done", State: factory.TaskDone, Owner: me, DoneAt: today},
	}
	g := afiGlanceOf("abir", now, loc, tasks, nil)
	if len(g.DidntFinish) != 1 || g.DidntFinish[0].ID != "f1" || g.DidntFinish[0].Step != "2 of 3 formats" {
		t.Fatalf("didnt_finish = %+v", g.DidntFinish)
	}
	if len(g.NeedsYouBy) != 2 || g.NeedsYouBy[0] != (api.AfiGlanceWorkstreamCount{Workstream: "launch", Count: 2}) || g.NeedsYouBy[1].Workstream != "billing" {
		t.Fatalf("needs_you_by = %+v", g.NeedsYouBy)
	}
	// Three open asks is light (under 5, PROTOCOL afi.glance day).
	if g.Day.Load != api.AfiDayLoadLight || g.Day.Track != api.AfiDayMostlyOnTrack {
		t.Fatalf("day = %+v", g.Day)
	}
	empty := afiGlanceOf("abir", now, loc, nil, nil)
	if empty.Day.Load != api.AfiDayLoadLight || empty.Day.Track != api.AfiDayOnTrack || empty.DidntFinish == nil || empty.NeedsYouBy == nil {
		t.Fatalf("empty day = %+v", empty)
	}
}

// Running is an agent at work: a person's own task in progress is not, and a
// task whose Ask was handed to someone else does not need its owner.
func TestAfiGlanceRunningIsAnAgentAndNeedsYouIsYourAsk(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 1, 15, 0, 0, 0, loc)
	today := "2026-12-01T09:00:00Z"
	me := factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "ann"}
	cat := &factory.PersonRef{ID: "cat"}
	tasks := []factory.WorkstreamTask{
		{ID: "r1", WS: "ws", Title: "Release notes", State: factory.TaskRunning, Owner: me, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "ann"}, UpdatedAt: today},
		{ID: "r2", WS: "ws", Title: "Afi drafts", State: factory.TaskRunning, Owner: me, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}, UpdatedAt: today},
		{ID: "n1", WS: "ws", Title: "Passed on", State: factory.TaskNeeds, Owner: me, Asks: []factory.TaskAsk{{ID: "a1", Decider: cat}}, UpdatedAt: today},
		{ID: "n2", WS: "ws", Title: "Mine to answer", State: factory.TaskNeeds, Owner: me, Ask: &factory.TaskAsk{ID: "a2"}, UpdatedAt: today},
		{ID: "n3", WS: "ws", Title: "Named me", State: factory.TaskNeeds, Owner: me, Asks: []factory.TaskAsk{{ID: "a3", Decider: &factory.PersonRef{ID: "Ann"}}}, UpdatedAt: today},
	}
	g := afiGlanceOf("ann", now, loc, tasks, nil)
	if g.Counts.Running != 1 || len(g.Running) != 1 || g.Running[0].ID != "r2" {
		t.Fatalf("running = %d %+v, want only Afi's task", g.Counts.Running, g.Running)
	}
	if g.Counts.NeedsYou != 2 {
		t.Fatalf("needs you = %d, want 2 (the Ask handed to cat is cat's)", g.Counts.NeedsYou)
	}
	// Walkthrough #67: cat owns none of these, but the Ask handed to her is hers.
	if c := afiGlanceOf("cat", now, loc, tasks, nil); c.Counts.NeedsYou != 1 || len(c.NeedsYouBy) != 1 || c.NeedsYouBy[0].Count != 1 || c.Counts.Running != 0 {
		t.Fatalf("cat's glance = %+v, want the one Ask handed to her and nothing of ann's", c.Counts)
	}
}
