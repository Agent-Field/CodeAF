package intake_test

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/route"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// supportTeam gives the floor a Support team whose requests land in its own
// Support queue workstream, received by priya.
func supportTeam(t *testing.T, st *store.Store) {
	t.Helper()
	if _, err := st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		all["ws_support"] = factory.OrgWorkstream{Name: "Support queue", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_support"}}
		return []string{"ws_support"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ChangeTeams(func(all *[]store.Team) error {
		*all = append(*all, store.Team{ID: "tm_support", Name: "Support", Members: []string{"priya"},
			Intake: &store.TeamIntake{Workstream: "ws_support", Receiver: "priya"}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

var toSupport = []route.Rule{{Name: "tickets", When: route.Match{Sources: []string{"jira"}}, Then: route.Action{Team: "tm_support", Start: route.StartBacklog}}}

func TestAVerifiedTicketARuleSendsToATeamLandsOnceInItsIntake(t *testing.T) {
	r, job := routedFloor(t, toSupport)
	supportTeam(t, r.st)
	for range 2 {
		if err := r.in.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	tasks, err := r.st.WorkstreamTasks("ws_support")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].Title != "Checkout button is grey" || tasks[0].Owner.ID != "priya" {
		t.Fatalf("the team's intake must hold the ticket once, received by priya: %+v", tasks)
	}
	got, _ := r.st.Get(job.ID)
	if got.Route != "tickets" || got.TeamRequest == nil || got.TeamRequest.Task != tasks[0].ID || len(r.started) != 0 {
		t.Fatalf("the job must name its rule and the request, and start nothing: %+v started %v", got, r.started)
	}
}

func TestAStrangersTicketIsNeverSentToATeam(t *testing.T) {
	r, job := routedFloor(t, toSupport)
	supportTeam(t, r.st)
	if err := r.st.Update(job.ID, func(cur *factory.Item) error { cur.Tier = factory.TierStranger; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := r.in.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tasks, _ := r.st.WorkstreamTasks("ws_support"); len(tasks) != 0 {
		t.Fatalf("a stranger's ticket must not reach the team: %+v", tasks)
	}
	if got, _ := r.st.Get(job.ID); got.RouteRefused == "" || got.TeamRequest != nil {
		t.Fatalf("the refusal must be kept on the job: %+v", got)
	}
}

func TestARuleSendingToATeamNamesNoRepositoryPipelineOrAgent(t *testing.T) {
	for _, then := range []route.Action{
		{Team: "tm_support", Repo: "acme/demo", Start: route.StartBacklog},
		{Team: "tm_support", Pipeline: "quick", Start: route.StartBacklog},
		{Team: "tm_support", RunOn: "node.fix", Start: route.StartBacklog},
	} {
		if _, err := route.Clean([]route.Rule{{Name: "x", Then: then}}); err == nil {
			t.Fatalf("%+v must be refused", then)
		}
	}
}
