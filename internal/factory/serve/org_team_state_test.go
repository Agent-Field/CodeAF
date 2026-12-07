package serve

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestOrganizationTeamFollowIsPersonalAndRevisionGuarded(t *testing.T) {
	o := newWSOrg(t)
	const endpoint = "/v1/teams/tm_growth/follow"
	var result struct {
		Following bool
		Revision  int
	}
	o.do(t, "mia", "GET", endpoint, -1, nil, 200, &result)
	if result.Following || result.Revision != 0 {
		t.Fatalf("initial state: %+v", result)
	}
	o.do(t, "mia", "PUT", endpoint, 0, map[string]bool{"following": true}, 200, &result)
	if !result.Following || result.Revision != 1 {
		t.Fatalf("saved state: %+v", result)
	}
	o.do(t, "mia", "PUT", endpoint, 0, map[string]bool{"following": false}, 409, nil)
	o.do(t, "abir", "GET", endpoint, -1, nil, 200, &result)
	if result.Following || result.Revision != 0 {
		t.Fatalf("another member's state: %+v", result)
	}
}

func TestOrganizationTeamSpendUsesOwnerAtPostingAndWeek(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Shared",
		Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_growth"}})
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1,
		sharesPut(factory.Share{Kind: "team", ID: "tm_platform", Role: factory.RoleView}), 200, nil)
	for _, item := range []store.Spend{
		{At: "2026-11-30T04:59:59Z", By: "santosh", USD: 3, Key: "before"},
		{At: "2026-11-30T05:00:00Z", By: "santosh", USD: 2, Key: "in"},
		{At: "2026-12-07T05:00:00Z", By: "santosh", USD: 4, Key: "after"},
	} {
		if _, err := o.st.AddSpend(ws.ID, item); err != nil {
			t.Fatal(err)
		}
	}
	planningAt := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	plan := store.AfiPlanningQuote{ID: "plan", WS: ws.ID, Person: "santosh", USD: .5, Expires: planningAt.Add(time.Minute)}
	if err := o.st.QuoteAfiPlanning(plan, planningAt); err != nil {
		t.Fatal(err)
	}
	if _, err := o.st.ReserveAfiPlanning(plan, planningAt, func(float64) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := o.st.SettleAfiPlanning(plan, .25); err != nil {
		t.Fatal(err)
	}
	var result struct{ USD float64 }
	query := "/spend?week=2026-11-30&tz=America%2FToronto"
	o.do(t, "mia", "GET", "/v1/teams/tm_growth"+query, -1, nil, 200, &result)
	if result.USD != 2.25 {
		t.Fatalf("attributed spend: %+v", result)
	}
	o.do(t, "abir", "GET", "/v1/teams/tm_growth"+query, -1, nil, 403, nil)
	o.do(t, "abir", "GET", "/v1/teams/tm_platform"+query, -1, nil, 200, &result)
	if result.USD != 0 {
		t.Fatalf("shared project spend was counted twice: %+v", result)
	}
}

func TestOrganizationTeamResourcesRequireCurrentRevisionAndConstrainChatSkills(t *testing.T) {
	o := newWSOrg(t)
	if err := os.WriteFile(filepath.Join(o.st.Root(), "org-skills.json"), []byte(`[
		{"id":"review","name":"Review","owner":"santosh","revision":1,"version":"1","skill_md":"Review the patch."}
	]`), 0600); err != nil {
		t.Fatal(err)
	}
	o.do(t, "owner", "PUT", "/v1/skills/review/scope", 0,
		map[string]any{"new_chats": true, "roles": []string{}, "scripts": "disabled"}, 200, nil)
	endpoint := "/v1/teams/tm_growth/resources"
	restrict := map[string]any{"skills": []string{}}
	o.do(t, "mia", "PUT", endpoint, 0, restrict, 403, nil)
	o.do(t, "owner", "PUT", endpoint, 0, restrict, 200, nil)
	o.do(t, "owner", "PUT", endpoint, 0, restrict, 409, nil)
	o.do(t, "owner", "PUT", endpoint, 1, map[string]any{"skills": []string{"unknown"}}, 422, nil)
	var seen []string
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		for _, skill := range turn.Skills {
			seen = append(seen, skill.ID)
		}
		return AgentTurnEnd{}, nil
	})
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Team project", Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_growth"}})
	chat := contractChat(t, o, ws.ID, "")
	say := func() {
		o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/agent/messages", -1, api.AgentMessageNew{Chat: chat.ID, Text: "Review this."}, 202, nil)
		o.settle()
	}
	say()
	if len(seen) != 0 {
		t.Fatalf("denied skill reached runner: %v", seen)
	}
	o.do(t, "owner", "PUT", endpoint, 1, map[string]any{"skills": []string{"review"}}, 200, nil)
	say()
	if len(seen) != 1 || seen[0] != "review" {
		t.Fatalf("permitted skill failed to reach runner: %v", seen)
	}
}
