package serve

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// AN ORGANIZATION'S CREWS ARE READ WITH THE ORGANIZATION'S OWN RULES: a crew
// is read by whoever could already know it, its person (and everyone once it
// is on the organization's list) or a person who sees a project it works in.
// The read says who started the crew and when, and its chat only to its
// person; it never carries the crew's instructions or helper brief.
func TestOrgCrewsReadWithTheOrganizationsRules(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Release"}).ID
	chat := contractChat(t, o, ws, "")
	contractWorkstreamShares(t, o, ws, "abir", "view")
	body := map[string]string{"name": "Release crew", "instructions": "Help plan this release.", "helper": "Review the plan for missing acceptance criteria."}
	var made api.OrgAgent
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/chats/"+chat.ID+"/crew", -1, body, http.StatusCreated, &made)

	var mine api.OrgCrewList
	o.do(t, "santosh", "GET", "/v1/crews", -1, nil, 200, &mine)
	if len(mine.Crews) != 1 {
		t.Fatalf("owner crews = %+v", mine)
	}
	c := mine.Crews[0]
	if c.ID != made.ID || c.Name != "Release crew" || c.StartedBy != "santosh" || !c.Mine || c.Chat != chat.ID ||
		len(c.Projects) != 1 || c.Projects[0].ID != ws || c.Projects[0].Name != "Release" {
		t.Fatalf("owner crew = %+v", c)
	}
	if _, err := time.Parse(time.RFC3339Nano, c.StartedAt); err != nil {
		t.Fatalf("started_at = %q: %v", c.StartedAt, err)
	}

	// Changing the helpers later keeps when the crew started.
	body["helper"] = "Check the rollback steps."
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/chats/"+chat.ID+"/crew", -1, body, http.StatusOK, nil)
	var again api.OrgCrew
	o.do(t, "santosh", "GET", "/v1/crews/"+made.ID, -1, nil, 200, &again)
	if again.StartedAt != c.StartedAt {
		t.Fatalf("started_at moved from %q to %q", c.StartedAt, again.StartedAt)
	}

	// A person who sees the project reads the crew, without its chat.
	var theirs api.OrgCrewList
	o.do(t, "abir", "GET", "/v1/crews", -1, nil, 200, &theirs)
	if len(theirs.Crews) != 1 || theirs.Crews[0].Chat != "" || theirs.Crews[0].Mine || theirs.Crews[0].StartedBy != "santosh" {
		t.Fatalf("project member crews = %+v", theirs)
	}
	var one api.OrgCrew
	o.do(t, "abir", "GET", "/v1/crews/"+made.ID, -1, nil, 200, &one)
	if one.ID != made.ID || one.Chat != "" {
		t.Fatalf("project member crew = %+v", one)
	}

	// Someone who sees neither the crew nor its project knows nothing of it.
	var none api.OrgCrewList
	o.do(t, "mia", "GET", "/v1/crews", -1, nil, 200, &none)
	if len(none.Crews) != 0 {
		t.Fatalf("an outsider reads crews: %+v", none)
	}
	o.do(t, "mia", "GET", "/v1/crews/"+made.ID, -1, nil, http.StatusNotFound, nil)

	// Nothing of the crew's words crosses.
	w := o.raw(t, "abir", "GET", "/v1/crews/"+made.ID, nil).Body.String()
	if strings.Contains(w, "Help plan") || strings.Contains(w, "acceptance criteria") {
		t.Fatalf("crew read carries its brief: %s", w)
	}
}

// A chat switched to Always on first and given helpers later started as a
// crew when the helpers came, not when its agent was made.
func TestACrewStartsWhenItsHelpersCome(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Release"}).ID
	chat := contractChat(t, o, ws, "")
	base := "/v1/workstreams/" + ws + "/chats/" + chat.ID
	var planner api.OrgAgent
	o.do(t, "santosh", "POST", base+"/always-on", -1, map[string]string{"name": "Planner", "instructions": "Plan."}, http.StatusCreated, &planner)
	if agents, err := o.h.config.Store.OrgAgents(); err != nil || !agents[planner.ID].CrewStartedAt.IsZero() {
		t.Fatalf("an Always on agent that is no crew has a crew start: %+v %v", agents[planner.ID], err)
	}
	o.now = o.now.Add(time.Hour)
	o.do(t, "santosh", "POST", base+"/crew", -1, map[string]string{"name": "Planner", "instructions": "Plan.", "helper": "Review."}, http.StatusOK, nil)
	var list api.OrgCrewList
	o.do(t, "santosh", "GET", "/v1/crews", -1, nil, 200, &list)
	if len(list.Crews) != 1 {
		t.Fatalf("crews = %+v", list)
	}
	at, err := time.Parse(time.RFC3339Nano, list.Crews[0].StartedAt)
	if err != nil || !at.Equal(o.now.UTC()) {
		t.Fatalf("started_at = %q, want %s", list.Crews[0].StartedAt, o.now.UTC().Format(time.RFC3339Nano))
	}
}

// A crew's read says how many messages its conversation holds, to everyone
// who may read the crew, and never what they say.
func TestACrewSaysHowManyMessagesItHolds(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Release"}).ID
	chat := contractChat(t, o, ws, "")
	contractWorkstreamShares(t, o, ws, "abir", "view")
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0, &turns))
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/agent/messages", -1, api.AgentMessageNew{Chat: chat.ID, Text: "Private plan one"}, 202, nil)
	o.settle()
	var made api.OrgAgent
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/chats/"+chat.ID+"/crew", -1,
		map[string]string{"name": "Release crew", "instructions": "Plan.", "helper": "Review."}, http.StatusCreated, &made)
	for _, who := range []string{"santosh", "abir"} {
		var c api.OrgCrew
		o.do(t, who, "GET", "/v1/crews/"+made.ID, -1, nil, 200, &c)
		if c.Messages == nil || *c.Messages != 2 {
			t.Fatalf("%s reads messages %v, want 2", who, *c.Messages)
		}
	}
	if body := o.raw(t, "abir", "GET", "/v1/crews/"+made.ID, nil).Body.String(); strings.Contains(body, "Private") {
		t.Fatalf("the crew read carries its conversation: %s", body)
	}
	o.do(t, "mia", "GET", "/v1/crews/"+made.ID, -1, nil, http.StatusNotFound, nil)
}

// A crew says when it last did anything, on its read and the list: the
// latest message in its conversation, or when it started when nothing has
// been said since. The list says how many agents its crews hold: each crew
// is its agent and the helper it brought, and neither is in another crew.
func TestACrewSaysWhenItLastDidAnything(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Release"}).ID
	chat := contractChat(t, o, ws, "")
	contractWorkstreamShares(t, o, ws, "abir", "view")
	var made api.OrgAgent
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/chats/"+chat.ID+"/crew", -1,
		map[string]string{"name": "Release crew", "instructions": "Plan.", "helper": "Review."}, http.StatusCreated, &made)
	started := o.now.UTC()
	check := func(who string, want time.Time) {
		t.Helper()
		var c api.OrgCrew
		o.do(t, who, "GET", "/v1/crews/"+made.ID, -1, nil, 200, &c)
		var list api.OrgCrewList
		o.do(t, who, "GET", "/v1/crews", -1, nil, 200, &list)
		for _, at := range []string{c.LastActivityAt, list.Crews[0].LastActivityAt} {
			if got, err := time.Parse(time.RFC3339Nano, at); err != nil || !got.Equal(want) {
				t.Fatalf("%s reads last activity %q, want %s", who, at, want)
			}
		}
		if list.Agents == nil || *list.Agents != 2 {
			t.Fatalf("%s reads %v agents, want 2", who, list.Agents)
		}
	}
	check("santosh", started)

	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0, &turns))
	o.now = o.now.Add(time.Hour)
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/agent/messages", -1, api.AgentMessageNew{Chat: chat.ID, Text: "Go"}, 202, nil)
	o.settle()
	for _, who := range []string{"santosh", "abir"} {
		check(who, o.now.UTC())
	}
	var none api.OrgCrewList
	o.do(t, "mia", "GET", "/v1/crews", -1, nil, 200, &none)
	if none.Agents == nil || *none.Agents != 0 {
		t.Fatalf("an outsider reads %v agents, want 0", none.Agents)
	}
}
