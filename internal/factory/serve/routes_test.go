package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/factory/route"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// /v1/routes: anyone signed in reads the routing table, the operator replaces
// it whole, a bad table or a stale expect is refused with the phase marker
// and changes nothing, and nobody unsigned gets either.
func TestFactoryRoutesRouteReadsReplacesAndRefusesWithoutSaving(t *testing.T) {
	f := peopleV2Setup(t, "team")
	var got store.KeptRoutes
	f.request(t, "GET", "/v1/routes", "operator-secret", nil, 200, &got)
	if got.Rules == nil || len(got.Rules) != 0 {
		t.Fatalf("a new factory has routes %#v", got)
	}
	table := []route.Rule{{Name: "jira", When: route.Match{Sources: []string{"jira"}}, Then: route.Action{Repo: "acme/api", Start: route.StartAuto}}}
	f.request(t, "PUT", "/v1/routes", "operator-secret", map[string]any{"rules": table}, 200, &got)
	if !reflect.DeepEqual(got.Rules, table) || got.ChangedBy == "" {
		t.Fatalf("saved %#v, want %#v with who changed it", got, table)
	}
	for _, bad := range []map[string]any{
		{},
		{"rules": []map[string]any{{"name": "x", "then": map[string]any{"start": "later"}}}},
		{"rules": []route.Rule{}, "expect": []route.Rule{}},
	} {
		w := identityRequest(f.h, "PUT", "/v1/routes", rulesBody(t, bad), "operator-secret", nil)
		if (w.Code != 422 && w.Code != 409) || w.Header().Get(api.PhaseHeader) != api.PhasePreMutation {
			t.Fatalf("bad body %v answered %d with phase %q: %s", bad, w.Code, w.Header().Get(api.PhaseHeader), w.Body)
		}
	}
	if saved, _ := f.st.Routes(); !reflect.DeepEqual(saved, table) {
		t.Fatalf("a refused write changed the table: %#v", saved)
	}
	f.request(t, "GET", "/v1/routes", "", nil, 401, nil)
	f.request(t, "PUT", "/v1/routes", "", map[string]any{"rules": table}, 401, nil)
}

// /v1/routes/test tries a table on the newest jobs without writing anything.
func TestFactoryRoutesTestTriesATableAndWritesNothing(t *testing.T) {
	f := peopleV2Setup(t, "team")
	made, err := f.st.Create(factory.Item{Repo: "acme/api", Num: 7, Kind: factory.KindIssue, Title: "Typo", Labels: []string{"bug"}, State: factory.StateNew})
	if err != nil {
		t.Fatal(err)
	}
	table := []route.Rule{
		{Name: "small", When: route.Match{Labels: []string{"bug"}, Ask: "Is it small?"}, Then: route.Action{Start: route.StartAuto}},
	}
	var got routesTried
	f.request(t, "POST", "/v1/routes/test", "operator-secret", map[string]any{"rules": table, "limit": 5}, 200, &got)
	if len(got.Jobs) != 1 || got.Jobs[0].Job != made.ID || got.Jobs[0].Outcome != "pending" || got.Jobs[0].Rule != "small" {
		t.Fatalf("tried %+v", got)
	}
	if kept, _ := f.st.Routes(); len(kept) != 0 {
		t.Fatalf("a test kept the table: %+v", kept)
	}
	if after, _ := f.st.Get(made.ID); after.Judged != nil || after.Route != "" {
		t.Fatalf("a test wrote on the job: %+v", after)
	}
	f.request(t, "POST", "/v1/routes/test", "operator-secret", map[string]any{}, 422, nil)
	f.request(t, "POST", "/v1/routes/test", "", map[string]any{"rules": table}, 401, nil)
}

// pipelinesFile is acme/api's file as the factory reads it: an issue and a
// docs pipeline, nothing called nope.
const pipelinesFile = "pipeline:\n  issue: [write]\n  docs: [write]\nsteps:\n  write:\n    prompt: write it\n"

// routedSetup is a team factory that reads acme/api's file, and cannot read
// acme/dark's.
func routedSetup(t *testing.T) *peopleV2Fixture {
	t.Helper()
	f := peopleV2Setup(t, "team")
	f.h.config.Pipeline = func(_ context.Context, repo, _ string) (pipeline.File, error) {
		if repo == "acme/dark" {
			return pipeline.File{}, errors.New("not readable now")
		}
		return pipeline.Parse(pipelinesFile)
	}
	return f
}

// A RULE NAMING A PIPELINE ITS REPOSITORY'S FILE DOES NOT LIST IS REFUSED AT
// THE SAVE, in the sentence the job's activity would have said, when that file
// can be read. One whose file cannot be read now is kept, as before.
func TestRoutesSetRefusesAPipelineTheRepositoryLacks(t *testing.T) {
	f := routedSetup(t)
	bad := []route.Rule{{Name: "nope pipeline", When: route.Match{Sources: []string{"jira"}}, Then: route.Action{Repo: "acme/api", Pipeline: "nope", Start: route.StartAuto}}}
	body := f.request(t, "PUT", "/v1/routes", "operator-secret", map[string]any{"rules": bad}, 422, nil)
	if !strings.Contains(body, "routing rule nope pipeline: acme/api has no pipeline nope") {
		t.Fatalf("refusal %s", body)
	}
	if saved, _ := f.st.Routes(); len(saved) != 0 {
		t.Fatalf("a refused table was saved: %+v", saved)
	}
	good := []route.Rule{
		{Name: "docs", When: route.Match{Labels: []string{"docs"}}, Then: route.Action{Repo: "acme/api", Pipeline: "docs", Start: route.StartAuto}},
		{Name: "unread", When: route.Match{Sources: []string{"jira"}}, Then: route.Action{Repo: "acme/dark", Pipeline: "nope", Start: route.StartBacklog}},
	}
	f.request(t, "PUT", "/v1/routes", "operator-secret", map[string]any{"rules": good}, 200, nil)
}

// routes_test SAYS A MATCHED RULE IS REFUSED, with the reason, rather than
// calling it matched while every job it touches stays unrouted.
func TestRoutesTestReportsARefusedRule(t *testing.T) {
	f := routedSetup(t)
	made, err := f.st.Create(factory.Item{Repo: "acme/api", Num: 7, Kind: factory.KindIssue, Title: "Typo", Labels: []string{"bug"}, State: factory.StateNew})
	if err != nil {
		t.Fatal(err)
	}
	table := []route.Rule{{Name: "bugs", When: route.Match{Labels: []string{"bug"}}, Then: route.Action{Pipeline: "nope", Start: route.StartAuto}}}
	var got routesTried
	f.request(t, "POST", "/v1/routes/test", "operator-secret", map[string]any{"rules": table}, 200, &got)
	if len(got.Jobs) != 1 || got.Jobs[0].Job != made.ID || got.Jobs[0].Outcome != "refused" || got.Jobs[0].Rule != "bugs" ||
		got.Jobs[0].Reason != "routing rule bugs: acme/api has no pipeline nope" {
		t.Fatalf("tried %+v", got)
	}
}

func TestFactoryRoutesReadCountsAndTrace(t *testing.T) {
	f := peopleV2Setup(t, "team")
	table := []route.Rule{
		{Name: "documentation", When: route.Match{Labels: []string{"docs"}}, Then: route.Action{Start: route.StartBacklog}},
		{Name: "ready", Then: route.Action{Start: route.StartBacklog}},
		{Name: "fallback", Then: route.Action{Start: route.StartBacklog}},
	}
	f.request(t, "PUT", "/v1/routes", "operator-secret", map[string]any{"rules": table}, 200, nil)
	_, err := f.st.Create(factory.Item{Repo: "acme/api", Num: 17, Kind: factory.KindIssue, Title: "Typo", Route: "ready"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		route.MatchCounts
	}
	f.request(t, "GET", "/v1/routes", "operator-secret", nil, 200, &got)
	if got.RecordedMatches["ready"] != 1 || got.RecordedMatchesByRepo["acme/api"]["ready"] != 1 {
		t.Fatalf("recorded matches: %#v", got.RecordedMatches)
	}
	var preview struct {
		Jobs []struct {
			Trace []string `json:"trace"`
		} `json:"jobs"`
	}
	f.request(t, "POST", "/v1/routes/test", "operator-secret", map[string]any{"rules": table}, 200, &preview)
	if len(preview.Jobs) != 1 || !reflect.DeepEqual(preview.Jobs[0].Trace, []string{"no_match", "matched", "not_reached"}) {
		t.Fatalf("preview: %+v", preview)
	}
}

func TestFactoryRoutesReadDoesNotRewriteLegacyJob(t *testing.T) {
	f := peopleV2Setup(t, "team")
	st := f.st
	writeLegacyRoutingJob(t, st)
	var got route.MatchCounts
	f.request(t, "GET", "/v1/routes", "operator-secret", nil, 200, &got)
	if got.RecordedMatchesByRepo["acme/api"]["docs"] != 1 {
		t.Fatalf("legacy routing assignment missing: %+v", got)
	}
	assertLegacyRoutingJobUnchanged(t, st)
}

const legacyRoutingJob = `{"schema":1,"revision":7,"item":{"Repo":"api","Product":"acme","Num":81,"Origin":"github","Route":"docs"}}`

func writeLegacyRoutingJob(t *testing.T, st *store.Store) {
	t.Helper()
	rules := []route.Rule{{Name: "docs", Then: route.Action{Start: route.StartBacklog, Pipeline: "documentation"}}}
	if _, err := st.SetRoutes(rules, factory.RulesChange{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.ItemPath(81), []byte(legacyRoutingJob), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertLegacyRoutingJobUnchanged(t *testing.T, st *store.Store) {
	t.Helper()
	raw, err := os.ReadFile(st.ItemPath(81))
	if err != nil || string(raw) != legacyRoutingJob {
		t.Fatalf("GET changed the saved job revision or data: %s, %v", raw, err)
	}
}

func TestFactoryRoutesReadBoundsRepoMatchCounts(t *testing.T) {
	f := peopleV2Setup(t, "team")
	writeLegacyRoutingJob(t, f.st)
	for i := 0; i < 130; i++ {
		if _, err := f.st.Create(factory.Item{Repo: fmt.Sprintf("acme/repo-%03d", i), Kind: factory.KindIssue, Route: "docs"}); err != nil {
			t.Fatal(err)
		}
	}
	var got struct {
		route.MatchCounts
		Truncated bool `json:"recorded_matches_by_repo_truncated"`
	}
	raw := f.request(t, "GET", "/v1/routes", "operator-secret", nil, 200, &got)
	if !got.Truncated || len(got.RecordedMatchesByRepo) != 128 || got.RecordedMatches["docs"] != 131 || len(raw) >= 1<<20 {
		t.Fatalf("by repo: %d rows, %d total matches, truncated=%v, %d bytes", len(got.RecordedMatchesByRepo), got.RecordedMatches["docs"], got.Truncated, len(raw))
	}
}

func TestFactoryRoutesReadChecksEachRepositoryOnce(t *testing.T) {
	h, token := repoIssuesFloor(t)
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.config.Store = st
	writeLegacyRoutingJob(t, st)
	for i := 1; i <= 2; i++ {
		if _, err := st.Create(factory.Item{Repo: "acme/unknown", Kind: factory.KindIssue, Num: i, Route: "docs"}); err != nil {
			t.Fatal(err)
		}
	}
	checks := 0
	repoIssuesGitHub(h, func(r *http.Request) (int, http.Header, string) {
		if r.URL.Path == "/repos/acme/unknown" {
			checks++
		}
		return 503, nil, "{}"
	})
	w := identityRequest(h, "GET", "/v1/routes", "", token, nil)
	if w.Code != 200 || checks != 1 || strings.Contains(w.Body.String(), "acme/unknown") {
		t.Fatalf("routes: HTTP %d, %d checks, %s", w.Code, checks, w.Body)
	}
}

func TestFactoryRoutePreviewKeepsBaseRowsUnderDeskReadLimit(t *testing.T) {
	f := peopleV2Setup(t, "solo")
	rules := make([]route.Rule, 100)
	for i := range rules {
		rules[i] = route.Rule{Name: fmt.Sprintf("rule-%03d", i), Then: route.Action{Start: route.StartBacklog}}
	}
	writeJobs := func(padding int) {
		t.Helper()
		for id := 1; id <= 200; id++ {
			titleSize := 4096 + padding/200
			if id <= padding%200 {
				titleSize++
			}
			raw, err := json.Marshal(map[string]any{"schema": 1, "revision": 1, "item": factory.Item{
				Kind: factory.KindIssue, Title: strings.Repeat("x", titleSize),
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f.st.ItemPath(id), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	read := func(padding int) int {
		t.Helper()
		var got struct {
			Jobs      []route.Tried `json:"jobs"`
			Truncated bool          `json:"trace_truncated"`
		}
		raw := f.request(t, "POST", "/v1/routes/test", "operator-secret", map[string]any{"rules": rules, "limit": 200}, 200, &got)
		if len(raw) > 1<<20 || len(got.Jobs) != 200 || !got.Truncated {
			t.Fatalf("preview: %d bytes, %d rows, truncated=%v", len(raw), len(got.Jobs), got.Truncated)
		}
		titles := 0
		for _, row := range got.Jobs {
			titles += len(row.Title)
			if row.Outcome != "matched" || row.Rule != "rule-000" || len(row.Trace) != 0 {
				t.Fatalf("preview changed base fields or retained a trace for job %d", row.Job)
			}
		}
		if titles != 200*4096+padding {
			t.Fatalf("retained %d title bytes", titles)
		}
		return len(raw)
	}
	writeJobs(0)
	size := read(0)
	const limit = 1 << 20
	padding := limit - size - 8
	writeJobs(padding)
	if size := read(padding); size != limit-8 {
		t.Fatalf("boundary reply: %d bytes", size)
	}
}

// D2-F07 "The AI's questions this week": per current rule, the questions kept
// on readable jobs in the last seven days, how many said yes, and what they
// cost. An older answer, or one for a rule no longer in the table, is not
// counted.
func TestFactoryRoutesReadCountsTheAIQuestionsThisWeek(t *testing.T) {
	f := peopleV2Setup(t, "team")
	table := []route.Rule{
		{Name: "api bugs", When: route.Match{Labels: []string{"bug"}, Ask: "Is this a small, well-specified bug fix?"}, Then: route.Action{Start: route.StartBacklog}},
		{Name: "docs", When: route.Match{Labels: []string{"docs"}, Ask: "Is this only words?"}, Then: route.Action{Start: route.StartBacklog}},
	}
	f.request(t, "PUT", "/v1/routes", "operator-secret", map[string]any{"rules": table}, 200, nil)
	now := f.now
	for i, judged := range []map[string]factory.RouteAnswer{
		{"api bugs": {Yes: true, Key: "k1", At: now.Add(-24 * time.Hour), USD: 0.0004}},
		{"api bugs": {Yes: false, Key: "k2", At: now.Add(-48 * time.Hour), USD: 0.0005}, "old rule": {Yes: true, Key: "k3", At: now}},
		{"api bugs": {Yes: true, Key: "k4", At: now.Add(-10 * 24 * time.Hour), USD: 0.0007}},
	} {
		if _, err := f.st.Create(factory.Item{Repo: "acme/api", Num: 30 + i, Kind: factory.KindIssue, Title: "Bug", Judged: judged}); err != nil {
			t.Fatal(err)
		}
	}
	var got struct {
		route.MatchCounts
	}
	f.request(t, "GET", "/v1/routes", "operator-secret", nil, 200, &got)
	week := got.QuestionsWeek["api bugs"]
	if week.Asked != 2 || week.Yes != 1 || fmt.Sprintf("%.4f", week.USD) != "0.0009" {
		t.Fatalf("api bugs this week = %+v", week)
	}
	if _, ok := got.QuestionsWeek["old rule"]; ok || len(got.QuestionsWeek) != 1 {
		t.Fatalf("questions this week = %+v", got.QuestionsWeek)
	}
}
