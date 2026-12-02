package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

func setupEvent(at int, who, kind, verb, object, detail string) record.Event {
	return record.Event{At: time.Date(2026, 11, 1, 0, 0, at, 0, time.UTC), Handle: who, Kind: kind, Verb: verb, Object: object, Detail: detail,
		Actor: record.Actor{Kind: "person", Name: "@" + who}}
}

// THE FEED SAYS WHO SET UP WHAT, newest first, one line per person and thing:
// library pages and agents added to one project are counted, and things since
// removed are left out.
func TestSetupFeedCountsAndOrdersWhatPeopleSetUp(t *testing.T) {
	names := setupNames{
		teams:       map[string]string{"tm_platform": "Platform"},
		workstreams: map[string]string{"ws_q1": "Q1 launch"},
		library:     map[string]bool{"lb_1": true, "lb_2": true},
	}
	events := []record.Event{
		setupEvent(1, "ivan", record.TeamChanged, "created team", "team:tm_platform", ""),
		setupEvent(2, "ivan", record.TeamChanged, "created team", "team:tm_gone", ""),
		setupEvent(3, "maya", record.WorkstreamChanged, "created workstream", "workstream:ws_q1", ""),
		setupEvent(4, "maya", record.WorkstreamChanged, "added agent", "workstream:ws_q1", ""),
		setupEvent(5, "lena", record.LibraryChanged, "added library page", "library:lb_1", ""),
		setupEvent(6, "maya", record.WorkstreamChanged, "added agent", "workstream:ws_q1", ""),
		setupEvent(7, "lena", record.LibraryChanged, "added library page", "library:lb_2", ""),
		setupEvent(8, "lena", record.LibraryChanged, "added library page", "library:lb_removed", ""),
		setupEvent(9, "farah", record.SpendingChanged, "changed spending defaults", "factory", ""),
		setupEvent(10, "priya", record.PipelinesChanged, "changed pipelines", "factory", pipelineChangeDetail([]string{"old"}, []string{"billing", "nightly"})),
		setupEvent(11, "maya", record.WorkstreamChanged, "changed workstream", "workstream:ws_q1", "purpose"),
		setupEvent(12, "priya", record.PipelinesChanged, "changed pipelines", "factory", pipelineChangeDetail([]string{"billing"}, nil)),
	}
	got := setupFeedItems(events, names, 20)
	want := []api.OrgSetupItem{
		{By: "priya", Kind: "pipeline", SubjectID: "pipeline-library", SubjectName: "Pipeline library", Count: 2, Words: "added 2 pipelines"},
		{By: "farah", Kind: "rule", SubjectID: "factory", SubjectName: "Factory rules", Count: 1, Words: "changed spending defaults"},
		{By: "lena", Kind: "library", SubjectID: "library", SubjectName: "Library", Count: 2, Words: "wrote 2 Library pages"},
		{By: "maya", Kind: "crew", SubjectID: "ws_q1", SubjectName: "Q1 launch", Count: 2, Words: "added 2 agents to Q1 launch"},
		{By: "maya", Kind: "project", SubjectID: "ws_q1", SubjectName: "Q1 launch", Count: 1, Words: "started Q1 launch"},
		{By: "ivan", Kind: "team", SubjectID: "tm_platform", SubjectName: "Platform", Count: 1, Words: "made the Platform team"},
	}
	if len(got) != len(want) {
		t.Fatalf("items = %+v", got)
	}
	for i := range want {
		g := got[i]
		g.At = time.Time{}
		if g != want[i] {
			t.Fatalf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if !got[0].At.Equal(events[9].At) || !got[2].At.Equal(events[6].At) {
		t.Fatalf("at is the newest event of each line: %+v", got)
	}
	if most := setupFeedItems(events, names, 2); len(most) != 2 || most[1].By != "farah" {
		t.Fatalf("at most 2 = %+v", most)
	}
}

func TestPipelineChangeDetailNamesAddedAndRemoved(t *testing.T) {
	if got := pipelineChangeDetail([]string{"a", "b"}, []string{"b", "c", "d"}); got != "added c, d; removed a" {
		t.Fatalf("detail = %q", got)
	}
	if got := pipelineChangeDetail([]string{"a"}, []string{"a"}); got != "" {
		t.Fatalf("no change = %q", got)
	}
}

// THE FEED SHOWS ONLY WHAT THE CALLER MAY SEE: a private workstream someone
// else made is not in it.
func TestSetupFeedLeavesOutWorkstreamsTheCallerCannotSee(t *testing.T) {
	o := newWSOrg(t)
	webhook, launch, _, brand := o.orgScene(t)
	var team api.Team
	o.do(t, "owner", "POST", "/v1/teams", -1, map[string]string{"name": "Support"}, 200, &team)
	var feed api.OrgSetupFeed
	o.do(t, "abir", "GET", "/v1/org/setup-feed?since=2000-01-01T00:00:00Z", -1, nil, 200, &feed)
	saw := map[string]bool{}
	for _, it := range feed.Items {
		saw[it.Kind+":"+it.SubjectID] = true
	}
	if !saw["project:"+webhook.ID] || !saw["team:"+team.ID] {
		t.Fatalf("abir's feed lacks what abir may see: %+v", feed.Items)
	}
	if saw["project:"+launch.ID] || saw["project:"+brand.ID] {
		t.Fatalf("abir's feed names a private workstream: %+v", feed.Items)
	}
	o.do(t, "abir", "GET", "/v1/org/setup-feed?since=yesterday", -1, nil, 422, nil)
}

// SETTING THE ORGANIZATION UP IS IN THE FEED: setting it up, by hand or from
// a card, naming and describing it, and setting its monthly cap. Other
// settings changes (a model key) are not set-up lines.
func TestSetupFeedShowsTheOrganizationBeingSetUp(t *testing.T) {
	events := []record.Event{
		setupEvent(1, "ivan", record.SettingsChanged, "set the organization up", "factory", "1 project, 2 teams, 3 people invited"),
		setupEvent(2, "maya", record.SettingsChanged, "set the organization up by hand", "factory", ""),
		setupEvent(3, "ivan", record.SettingsChanged, "named the organization", "factory", "Acme"),
		setupEvent(4, "ivan", record.SettingsChanged, "described the organization", "factory", "We build"),
		setupEvent(5, "farah", record.SpendingChanged, "set organization monthly cap", "factory", ""),
		setupEvent(6, "ivan", record.SettingsChanged, "set model key", "factory", "openrouter"),
	}
	got := setupFeedItems(events, setupNames{}, 20)
	want := []api.OrgSetupItem{
		{By: "farah", Kind: "rule", SubjectID: "factory", SubjectName: "Factory rules", Count: 1, Words: "set organization monthly cap"},
		{By: "ivan", Kind: "organization", SubjectID: "factory", SubjectName: "Organization", Count: 1, Words: "described the organization"},
		{By: "ivan", Kind: "organization", SubjectID: "factory", SubjectName: "Organization", Count: 1, Words: "named the organization"},
		{By: "maya", Kind: "organization", SubjectID: "factory", SubjectName: "Organization", Count: 1, Words: "set the organization up by hand"},
		{By: "ivan", Kind: "organization", SubjectID: "factory", SubjectName: "Organization", Count: 1, Words: "set the organization up"},
	}
	if len(got) != len(want) {
		t.Fatalf("items = %+v", got)
	}
	for i := range want {
		g := got[i]
		g.At = time.Time{}
		if g != want[i] {
			t.Fatalf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
