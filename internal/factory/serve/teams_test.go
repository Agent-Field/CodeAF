package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// teamsFixture is a team organization whose operator holds operator-secret,
// with priya and raj signed in as members.
func teamsFixture(t *testing.T) (f *peopleV2Fixture, priya, raj string) {
	t.Helper()
	f = peopleV2Setup(t, api.FactoryTeam)
	g := &fakeGitHub{t: t, login: "priya"}
	f.h.config.GitHubClientID = "client"
	f.h.config.GitHubHTTPClient = g.client()
	priya = signInHandle(t, f.h, g, &f.now, "priya", "operator-secret")
	raj = signInHandle(t, f.h, g, &f.now, "raj", "operator-secret")
	return f, priya, raj
}

// ownsStub answers a fixed ownership for every team.
type ownsStub map[string]bool

func (o ownsStub) TeamOwnsWorkstream(team string) (bool, error) { return o[team], nil }

func TestOnlyTheOperatorShapesTeamsAndEveryMemberReadsThem(t *testing.T) {
	f, priya, raj := teamsFixture(t)
	const op = "operator-secret"

	var platform api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "  Platform  "}, 200, &platform)
	if !strings.HasPrefix(platform.ID, "tm_") || len(platform.ID) != len("tm_")+26 || platform.Name != "Platform" ||
		platform.Members == nil || len(platform.Members) != 0 || platform.CreatedAt.IsZero() {
		t.Fatalf("created: %+v", platform)
	}
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "platform"}, 409, nil)
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "  "}, 422, nil)
	f.request(t, "POST", "/v1/teams", priya, api.TeamName{Name: "Growth"}, 403, nil)

	var growth api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Growth"}, 200, &growth)
	f.request(t, "PATCH", "/v1/teams/"+growth.ID, op, api.TeamName{Name: "PLATFORM"}, 409, nil)
	f.request(t, "PATCH", "/v1/teams/"+growth.ID, priya, api.TeamName{Name: "Sales"}, 403, nil)
	f.request(t, "PATCH", "/v1/teams/tm_nope", op, api.TeamName{Name: "Sales"}, 404, nil)

	// Membership only for people the organization already has.
	var got api.Team
	f.request(t, "PUT", "/v1/teams/"+platform.ID+"/members/Priya", op, nil, 200, &got)
	f.request(t, "PUT", "/v1/teams/"+platform.ID+"/members/raj", op, nil, 200, &got)
	if strings.Join(got.Members, ",") != "priya,raj" {
		t.Fatalf("members: %+v", got)
	}
	f.request(t, "PUT", "/v1/teams/"+platform.ID+"/members/stranger", op, nil, 422, nil)
	f.request(t, "PUT", "/v1/teams/"+platform.ID+"/members/raj", priya, nil, 403, nil)
	f.request(t, "PUT", "/v1/teams/"+growth.ID+"/members/priya", op, nil, 200, nil)
	f.request(t, "DELETE", "/v1/teams/"+platform.ID+"/members/raj", raj, nil, 403, nil)
	f.request(t, "DELETE", "/v1/teams/"+platform.ID+"/members/raj", op, nil, 200, &got)
	if strings.Join(got.Members, ",") != "priya" {
		t.Fatalf("after removing raj: %+v", got)
	}

	var me api.Me
	f.request(t, "GET", "/v1/me", priya, nil, 200, &me)
	if me.Operator || len(me.Teams) != 2 {
		t.Fatalf("priya's me: operator=%v teams=%v", me.Operator, me.Teams)
	}
	raw := f.request(t, "GET", "/v1/me", raj, nil, 200, nil)
	if !strings.Contains(raw, `"teams":[]`) {
		t.Fatalf("a person in no team must say an empty list: %s", raw)
	}

	// Teams survive a restart, in name order, and a member reads them all.
	f.h.Close()
	f.h = New(f.seam, f.cfg)
	t.Cleanup(f.h.Close)
	var list api.Teams
	f.request(t, "GET", "/v1/teams", raj, nil, 200, &list)
	if len(list.Teams) != 2 || list.Teams[0].Name != "Growth" || list.Teams[1].Name != "Platform" ||
		strings.Join(list.Teams[1].Members, ",") != "priya" {
		t.Fatalf("after restart: %+v", list)
	}
	if teams := f.h.Membership().TeamsOf("@Priya"); len(teams) != 2 {
		t.Fatalf("TeamsOf: %v", teams)
	}
	if members := f.h.Membership().Members(platform.ID); strings.Join(members, ",") != "priya" {
		t.Fatalf("Members: %v", members)
	}
}

func TestConcurrentTeamAddsRecordOneMembershipChange(t *testing.T) {
	f, member, other := teamsFixture(t)
	const op = "operator-secret"
	var team api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Engineering"}, 200, &team)
	path := "/v1/teams/" + team.ID + "/members/priya"
	var requests sync.WaitGroup
	for range 5 {
		requests.Go(func() {
			w := identityRequest(f.h, "PUT", path, "", op, nil)
			if w.Code != 200 {
				t.Errorf("add: %d %s", w.Code, w.Body)
			}
		})
	}
	requests.Wait()
	f.request(t, "PUT", path, op, nil, 200, &team)
	if !slices.Equal(team.Members, []string{"priya"}) {
		t.Fatalf("team members: %v", team.Members)
	}
	var activity struct{ Events []record.Event }
	f.request(t, "GET", "/v1/activity?on=team:"+team.ID, member, nil, 200, &activity)
	if got := said(activity.Events); got != "owner created team; owner added to team" {
		t.Errorf("team activity: %s", got)
	}
	events, _, err := live.Read(f.st.Root())
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range events {
		if event.Kind == api.TeamChangedKind {
			count++
		}
	}
	if count != 2 {
		t.Errorf("got %d team change events, want one for creation and one for addition", count)
	}
	read := func(token string) []factory.ActivityNotice {
		var feed factory.ActivityFeed
		f.request(t, "GET", "/v1/profile/activity", token, nil, 200, &feed)
		return feed.Notices
	}
	const title = "Added to Engineering"
	notices, unread := noticesTitled(read(member), title)
	if len(notices) != 1 || unread != 1 || notices[0].Target != (factory.ActivityTarget{Kind: "team", Object: team.ID}) {
		t.Fatalf("want one unread team notice, got %+v", notices)
	}
	if notices, _ := noticesTitled(read(other), title); len(notices) > 0 {
		t.Fatalf("team notice leaked to someone who was not added: %+v", notices)
	}
	f.request(t, "DELETE", path, op, nil, 200, nil)
	if notices, _ := noticesTitled(read(member), title); len(notices) > 0 {
		t.Fatalf("after removal the team notice must be redacted: %+v", notices)
	}
	f.request(t, "PUT", path, op, nil, 200, nil)
	notices, _ = noticesTitled(read(member), title)
	if len(notices) != 2 || notices[0].ID == notices[1].ID {
		t.Fatalf("a later addition has a new notice: %+v", notices)
	}
}

func TestATeamThatOwnsAWorkstreamCannotBeDeleted(t *testing.T) {
	f, priya, _ := teamsFixture(t)
	const op = "operator-secret"
	var team api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Platform"}, 200, &team)

	owns := ownsStub{team.ID: true}
	f.h.SetTeamOwnership(owns)
	body := f.request(t, "DELETE", "/v1/teams/"+team.ID, op, nil, 409, nil)
	if !strings.Contains(body, "owns a workstream") {
		t.Fatalf("refusal: %s", body)
	}
	f.request(t, "DELETE", "/v1/teams/"+team.ID, priya, nil, 403, nil)

	owns[team.ID] = false
	f.request(t, "DELETE", "/v1/teams/"+team.ID, op, nil, 204, nil)
	f.request(t, "DELETE", "/v1/teams/"+team.ID, op, nil, 404, nil)
	var list api.Teams
	f.request(t, "GET", "/v1/teams", op, nil, 200, &list)
	if len(list.Teams) != 0 {
		t.Fatalf("deleted team still listed: %+v", list)
	}
}

func TestRemovingAPersonTakesThemOutOfEveryTeamAndSaysSo(t *testing.T) {
	f, _, _ := teamsFixture(t)
	const op = "operator-secret"
	var a, b api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Platform"}, 200, &a)
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Growth"}, 200, &b)
	for _, id := range []string{a.ID, b.ID} {
		f.request(t, "PUT", "/v1/teams/"+id+"/members/priya", op, nil, 200, nil)
		f.request(t, "PUT", "/v1/teams/"+id+"/members/raj", op, nil, 200, nil)
	}

	f.request(t, "DELETE", "/v1/people/priya/sessions", op, nil, 200, nil)
	var list api.Teams
	f.request(t, "GET", "/v1/teams", op, nil, 200, &list)
	for _, team := range list.Teams {
		if strings.Join(team.Members, ",") != "raj" {
			t.Fatalf("%s still names priya: %+v", team.Name, team)
		}
	}
	if teams := f.h.Membership().TeamsOf("priya"); len(teams) != 0 {
		t.Fatalf("priya is still in %v", teams)
	}

	// Every change above went out on the event stream as
	// {"kind":"team.changed","id"}, the last two for priya leaving each team.
	events, _, err := live.Read(f.st.Root())
	if err != nil {
		t.Fatal(err)
	}
	var changed []api.OrgChanged
	var lastEvent live.Event
	for _, e := range events {
		if e.Kind != api.TeamChangedKind {
			continue
		}
		lastEvent = e
		var c api.OrgChanged
		if err := json.Unmarshal(e.Data, &c); err != nil || c.Kind != api.TeamChangedKind {
			t.Fatalf("event data: %s %v", e.Data, err)
		}
		changed = append(changed, c)
	}
	if len(changed) != 8 {
		t.Fatalf("want 8 team.changed events (2 made, 4 joins, 2 leaves), got %d: %+v", len(changed), changed)
	}
	last := map[string]bool{changed[6].ID: true, changed[7].ID: true}
	if !last[a.ID] || !last[b.ID] {
		t.Fatalf("leaving events: %+v", changed[6:])
	}
	if out, ok := f.h.liveForViewer(nil, lastEvent); !ok || out.Kind != api.TeamChangedKind {
		t.Fatalf("team.changed is for every member: %+v %v", out, ok)
	}
}

func TestTheOperatorNamesATeamLeadFromItsMembers(t *testing.T) {
	f, priya, _ := teamsFixture(t)
	const op = "operator-secret"
	var team api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Platform"}, 200, &team)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/members/priya", op, nil, 200, nil)

	f.request(t, "PUT", "/v1/teams/"+team.ID+"/lead", op, map[string]string{"lead": "raj"}, 422, nil)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/lead", priya, map[string]string{"lead": "priya"}, 403, nil)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/lead", op, map[string]string{"lead": "@Priya"}, 200, &team)
	if team.Lead != "priya" {
		t.Fatalf("lead: %+v", team)
	}
	var left api.Team // fresh: an empty lead is left out of the reply
	f.request(t, "DELETE", "/v1/teams/"+team.ID+"/members/priya", op, nil, 200, &left)
	if left.Lead != "" {
		t.Fatalf("removing the lead must clear it: %+v", left)
	}
}

func TestATeamTakesRequestsIntoAWorkstreamItOwns(t *testing.T) {
	f, priya, raj := teamsFixture(t)
	const op = "operator-secret"
	var team api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Support"}, 200, &team)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/members/priya", op, nil, 200, nil)
	var ws api.Workstream
	f.request(t, "POST", "/v1/workstreams", op, map[string]any{"name": "Support queue", "owner": map[string]string{"kind": "team", "id": team.ID}}, 201, &ws)

	f.request(t, "POST", "/v1/teams/"+team.ID+"/requests", raj, map[string]string{"title": "Refund"}, 409, nil)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/intake", priya, api.TeamIntake{Workstream: ws.ID}, 403, nil)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/intake", op, api.TeamIntake{Workstream: "ws_nope"}, 422, nil)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/intake", op, api.TeamIntake{Workstream: ws.ID, Receiver: "raj"}, 422, nil)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/intake", op, api.TeamIntake{Workstream: ws.ID, Receiver: "priya"}, 200, &team)
	if team.Intake == nil || team.Intake.Receiver != "priya" {
		t.Fatalf("intake: %+v", team.Intake)
	}
	var sent api.RequestSent
	f.request(t, "POST", "/v1/teams/"+team.ID+"/requests", raj, map[string]string{"title": "Refund"}, 201, &sent)
	if sent.WS != ws.ID || sent.Owner.ID != "priya" {
		t.Fatalf("sent: %+v", sent)
	}
	var left api.Team // fresh: an empty receiver is left out of the reply
	f.request(t, "DELETE", "/v1/teams/"+team.ID+"/members/priya", op, nil, 200, &left)
	if left.Intake == nil || left.Intake.Receiver != "" {
		t.Fatalf("receiver must leave with the member: %+v", left.Intake)
	}
}

// A team's lead sets their own team's intake, and only that: the operator
// keeps full control, and naming no lead takes the grant back.
func TestATeamLeadSetsTheirOwnTeamsIntakeOnly(t *testing.T) {
	f, priya, raj := teamsFixture(t)
	const op = "operator-secret"
	var support, sales api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Support"}, 200, &support)
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Sales"}, 200, &sales)
	for _, id := range []string{support.ID, sales.ID} {
		f.request(t, "PUT", "/v1/teams/"+id+"/members/priya", op, nil, 200, nil)
		f.request(t, "PUT", "/v1/teams/"+id+"/members/raj", op, nil, 200, nil)
	}
	f.request(t, "PUT", "/v1/teams/"+support.ID+"/lead", op, map[string]string{"lead": "priya"}, 200, nil)
	var ws, salesWS api.Workstream
	f.request(t, "POST", "/v1/workstreams", op, map[string]any{"name": "Support queue", "owner": map[string]string{"kind": "team", "id": support.ID}}, 201, &ws)
	f.request(t, "POST", "/v1/workstreams", op, map[string]any{"name": "Sales queue", "owner": map[string]string{"kind": "team", "id": sales.ID}}, 201, &salesWS)

	// The lead sets their own team's intake, with its rules.
	f.request(t, "PUT", "/v1/teams/"+support.ID+"/intake", priya, api.TeamIntake{Workstream: salesWS.ID}, 422, nil)
	var got api.Team
	f.request(t, "PUT", "/v1/teams/"+support.ID+"/intake", priya, api.TeamIntake{Workstream: ws.ID, Receiver: "raj"}, 200, &got)
	if got.Intake == nil || got.Intake.Receiver != "raj" {
		t.Fatalf("intake: %+v", got.Intake)
	}
	// Not another team's, nor anything else about their own team.
	f.request(t, "PUT", "/v1/teams/"+sales.ID+"/intake", priya, api.TeamIntake{Workstream: salesWS.ID}, 403, nil)
	f.request(t, "PUT", "/v1/teams/"+support.ID+"/intake", raj, api.TeamIntake{}, 403, nil)
	f.request(t, "PATCH", "/v1/teams/"+support.ID, priya, api.TeamName{Name: "Help"}, 403, nil)
	f.request(t, "PUT", "/v1/teams/"+support.ID+"/lead", priya, map[string]string{"lead": "raj"}, 403, nil)

	// Every change records who made it, and a lead does not act as operator.
	events, err := f.h.config.Record.Since(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var intakeBy []string
	for _, e := range events {
		if e.Verb == "set team intake" {
			intakeBy = append(intakeBy, fmt.Sprintf("%s/%v", e.Handle, e.Actor.Operator))
		}
	}
	if strings.Join(intakeBy, ",") != "priya/false" {
		t.Fatalf("intake changes recorded as %v", intakeBy)
	}

	// The operator still sets it, and naming no lead takes the grant back.
	f.request(t, "PUT", "/v1/teams/"+support.ID+"/intake", op, api.TeamIntake{Workstream: ws.ID}, 200, nil)
	f.request(t, "PUT", "/v1/teams/"+support.ID+"/lead", op, map[string]string{"lead": ""}, 200, nil)
	f.request(t, "PUT", "/v1/teams/"+support.ID+"/intake", priya, api.TeamIntake{}, 403, nil)
}

// A TEAM WHOSE INTAKE REVIEWS HOLDS EACH REQUEST on an Ask to its lead.
func TestATeamThatReviewsHoldsEachRequestForItsLead(t *testing.T) {
	f, _, raj := teamsFixture(t)
	const op = "operator-secret"
	var team api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Support"}, 200, &team)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/members/priya", op, nil, 200, nil)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/lead", op, map[string]string{"lead": "priya"}, 200, nil)
	var ws api.Workstream
	f.request(t, "POST", "/v1/workstreams", op, map[string]any{"name": "Support queue", "owner": map[string]string{"kind": "team", "id": team.ID}}, 201, &ws)
	f.request(t, "PUT", "/v1/teams/"+team.ID+"/intake", op, map[string]any{"workstream": ws.ID, "review": true}, 200, &team)
	if team.Intake == nil || !team.Intake.Review {
		t.Fatalf("intake: %+v", team.Intake)
	}
	var sent api.RequestSent
	f.request(t, "POST", "/v1/teams/"+team.ID+"/requests", raj, map[string]string{"title": "Refund"}, 201, &sent)
	tasks, err := f.h.config.Store.WorkstreamTasks(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(tasks, func(x factory.WorkstreamTask) bool { return x.ID == sent.ID })
	if i < 0 {
		t.Fatalf("no task %s", sent.ID)
	}
	asks := factory.OpenAsks(tasks[i])
	if tasks[i].State != factory.TaskNeeds || len(asks) != 1 || !factory.IsTeamReviewAsk(asks[0]) || asks[0].Decider.ID != "priya" {
		t.Fatalf("held request = %+v", tasks[i])
	}
}
