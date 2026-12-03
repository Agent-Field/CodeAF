package serve

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A REPOSITORY'S SPEND IS PLACED ON THE DAY ITS RUN STARTED, in the factory's
// own zone. Job 2
// started at 23:30 on 30 September in the factory's zone, which is already
// 1 October in UTC: it is September's. Job 4 never ran, so its chat's spend is
// placed on the day it was created. A job that spent nothing is not counted.
func TestSpendByRepoPlacesEachJobOnItsRunsStartDay(t *testing.T) {
	h, clock, g := visibilityFloor(t, map[string]map[string]bool{"priya": {"acme/api": true}})
	priya := signViewer(t, h, g, clock, "priya")
	zone, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Skipf("no zone database: %v", err)
	}
	at := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, zone)
	}
	h.config.Now = func() time.Time { return at(time.November, 1, 9, 0) }
	snapshot := factory.Snapshot{Repos: []factory.Repo{{Name: "acme/api"}, {Name: "acme/web"}}, Items: []factory.Item{
		{ID: 1, Repo: "acme/api", State: factory.StateShipped, Stream: &factory.Stream{Started: at(time.October, 3, 10, 0), Spent: 1.25}},
		{ID: 2, Repo: "acme/api", State: factory.StateShipped, Stream: &factory.Stream{Started: at(time.September, 30, 23, 30), Spent: 2}},
		{ID: 3, Repo: "acme/web", State: factory.StateShipped, Stream: &factory.Stream{Started: at(time.October, 5, 8, 0), Spent: 0.75}},
		{ID: 4, Repo: "acme/api", State: factory.StateNew, Created: at(time.October, 7, 12, 0), ChatSpent: 0.125},
		{ID: 5, Repo: "acme/api", State: factory.StateRunning, Stream: &factory.Stream{Started: at(time.October, 8, 12, 0)}},
		{ID: 6, Repo: "acme/web", State: factory.StateRunning, Stream: &factory.Stream{Started: at(time.November, 1, 1, 0), Spent: 3}},
	}}
	h.seam.Load = func() (factory.Snapshot, error) { return snapshot, nil }
	read := func(token, query string, status int) api.SpendByRepo {
		t.Helper()
		w := identityRequest(h, "GET", "/v1/spend/repos"+query, "", token, nil)
		var out api.SpendByRepo
		if w.Code != status {
			t.Fatalf("GET %s = %d %s", query, w.Code, w.Body)
		}
		if status == 200 && json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("GET %s answered %s", query, w.Body)
		}
		return out
	}
	october := "?from=2026-10-01&to=2026-10-31"
	want := api.SpendByRepo{From: "2026-10-01", To: "2026-10-31", TimeZone: "America/Chicago", TotalUSD: 2.125, Repos: []api.RepoSpend{
		{Repo: "acme/api", SpentUSD: 1.375, Jobs: 2},
		{Repo: "acme/web", SpentUSD: 0.75, Jobs: 1},
	}}
	if got := read("floor-secret", october, 200); !reflect.DeepEqual(got, want) {
		t.Fatalf("owner's October = %+v, want %+v", got, want)
	}
	want = api.SpendByRepo{From: "2026-09-01", To: "2026-09-30", TimeZone: "America/Chicago", TotalUSD: 2, Repos: []api.RepoSpend{{Repo: "acme/api", SpentUSD: 2, Jobs: 1}}}
	if got := read("floor-secret", "?from=2026-09-01&to=2026-09-30", 200); !reflect.DeepEqual(got, want) {
		t.Fatalf("September = %+v, want %+v", got, want)
	}
	if got := read("floor-secret", "?from=2025-11-02&to=2026-11-02", 200); got.TotalUSD != 7.125 {
		t.Fatalf("366 days = %+v", got)
	}
	if got := read("floor-secret", "?from=2026-01-01&to=2026-01-31", 200); got.Repos == nil || len(got.Repos) != 0 || got.TotalUSD != 0 {
		t.Fatalf("an empty month = %+v, want repos []", got)
	}
	for _, bad := range []string{"", "?from=2026-10-01", "?to=2026-10-31", "?from=2026-10-31&to=2026-10-01", "?from=2025-11-01&to=2026-11-02", "?from=10/01/2026&to=2026-10-31"} {
		read("floor-secret", bad, 422)
	}
	// The operator's phone reads the whole day. A member's phone reads the day
	// of their own jobs (scope "mine"): priya can read acme/api and started
	// nothing, so her day is $0, whatever the repositories she reads spent.
	for _, tc := range []struct {
		token, scope string
		total        float64
	}{{"floor-secret", "all", 3}, {priya, "mine", 0}} {
		w := identityRequest(h, "GET", "/v1/phone/spend/today", "", tc.token, nil)
		var today struct {
			TodayUSD float64  `json:"today_usd"`
			Currency string   `json:"currency"`
			Day      string   `json:"day"`
			Limit    string   `json:"limit"`
			Cap      *float64 `json:"cap_usd"`
			Scope    string   `json:"scope"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &today) != nil ||
			today.TodayUSD != tc.total || today.Currency != "USD" || today.Day != "2026-11-01" ||
			today.Limit != "none" || today.Cap != nil || today.Scope != tc.scope {
			t.Fatalf("phone daily spend, want $%g with scope %q: %d %s", tc.total, tc.scope, w.Code, w.Body)
		}
	}
	// A clock in the process's Local zone names the zone it was read from;
	// a name nothing can resolve is left off rather than answered as "Local".
	h.config.Now = func() time.Time { return time.Now().In(time.Local) }
	t.Setenv("TZ", "Europe/London")
	if got := read("floor-secret", october, 200); got.TimeZone != "Europe/London" {
		t.Fatalf("Local with TZ=Europe/London answered time_zone %q", got.TimeZone)
	}
	if got := zoneName(time.FixedZone("Local", 0), func(string) (string, bool) { return "", false }, func(string) (string, error) { return "", os.ErrNotExist }); got != "" {
		t.Fatalf("an unresolvable Local answered %q, want it omitted", got)
	}
	if got := zoneName(time.FixedZone("Local", 0), func(string) (string, bool) { return "", false }, func(string) (string, error) { return "/usr/share/zoneinfo/Asia/Kolkata", nil }); got != "Asia/Kolkata" {
		t.Fatalf("Local read from /etc/localtime answered %q", got)
	}
	if w := identityRequest(h, "POST", "/v1/spend/repos"+october, "", "floor-secret", nil); w.Code != 405 {
		t.Fatalf("POST = %d", w.Code)
	}
}

// A PERSONAL JOB ON A FOLDER ON THIS COMPUTER IS SPEND LIKE ANY OTHER: its
// receipt counts in the repository and the model split under the folder's
// name, never its absolute path. In an organization both reports are the
// admin's, so a member is refused before any dollars or names are read.
func TestSpendCountsAFolderJobUnderTheFoldersName(t *testing.T) {
	h, clock, g := visibilityFloor(t, map[string]map[string]bool{"priya": {"acme/api": true}})
	priya := signViewer(t, h, g, clock, "priya")
	h.config.Now = func() time.Time { return time.Date(2026, time.November, 1, 9, 0, 0, 0, time.UTC) }
	day := time.Date(2026, time.October, 3, 10, 0, 0, 0, time.UTC)
	flash := []factory.ModelUse{{Model: "deepseek/deepseek-v4.1-flash", USD: .12, Calls: 61, Input: 1000, Output: 200}}
	snapshot := factory.Snapshot{Repos: []factory.Repo{{Name: "acme/api"}}, Items: []factory.Item{
		{ID: 1, Repo: "acme/api", State: factory.StateShipped, Stream: &factory.Stream{Started: day, Spent: .5}},
		{ID: 2, Repo: "/home/someone/src/compass", State: factory.StateShipped, Stream: &factory.Stream{Started: day, Spent: .12, Models: flash}},
	}}
	h.seam.Load = func() (factory.Snapshot, error) { return snapshot, nil }
	get := func(token, path string, out any) string {
		t.Helper()
		w := identityRequest(h, "GET", path+"?from=2026-10-01&to=2026-10-31", "", token, nil)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("GET %s = %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	var repos api.SpendByRepo
	body := get("floor-secret", "/v1/spend/repos", &repos)
	want := []api.RepoSpend{{Repo: "acme/api", SpentUSD: .5, Jobs: 1}, {Repo: "compass", SpentUSD: .12, Jobs: 1}}
	if !reflect.DeepEqual(repos.Repos, want) || repos.TotalUSD != .62 {
		t.Fatalf("owner's repos = %+v, want %+v totalling 0.62", repos, want)
	}
	var models api.SpendByModel
	body += get("floor-secret", "/v1/spend/models", &models)
	if len(models.Models) != 1 || models.Models[0].Model != "deepseek/deepseek-v4.1-flash" || models.Models[0].CostUSD != .12 || models.Models[0].Jobs != 1 || models.Models[0].Calls != 61 {
		t.Fatalf("owner's models = %+v, want the folder job's flash calls", models)
	}
	if models.UnknownUSD != .5 {
		t.Fatalf("unknown = %g, want the repo job's unrecorded 0.5", models.UnknownUSD)
	}
	for _, path := range []string{"/v1/spend/repos", "/v1/spend/models"} {
		w := identityRequest(h, "GET", path+"?from=2026-10-01&to=2026-10-31", "", priya, nil)
		if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "compass") {
			t.Fatalf("priya's GET %s = %d, want 403 and no folder name: %s", path, w.Code, w.Body)
		}
		body += w.Body.String()
	}
	if strings.Contains(body, "/home/") {
		t.Fatalf("spend answered a folder's path: %s", body)
	}
}

func TestOrganizationSpendReportsRequireAdmin(t *testing.T) {
	// Even permission to every repository does not grant access to organization reports.
	h, clock, g := visibilityFloor(t, map[string]map[string]bool{"priya": {"acme/api": true, "acme/web": true}})
	priya := signViewer(t, h, g, clock, "priya")
	h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{}, nil
	}
	for _, path := range []string{"/v1/spend/models", "/v1/spend/repos"} {
		t.Run(path, func(t *testing.T) {
			url := path + "?from=2026-10-01&to=2026-10-31"
			for _, tc := range []struct {
				token string
				want  int
			}{
				{"floor-secret", 200},
				{priya, 403},
			} {
				w := identityRequest(h, "GET", url, "", tc.token, nil)
				if w.Code != tc.want {
					t.Fatalf("GET %s = %d, want %d: %s", url, w.Code, tc.want, w.Body)
				}
			}
		})
	}
}

func TestSignedInAdminControlsOrganizationSpending(t *testing.T) {
	org := newWSOrg(t, func(seam *factory.Seam) {
		seam.Load = func() (factory.Snapshot, error) { return factory.Snapshot{}, nil }
	})
	query := "?from=2026-10-01&to=2026-10-31"
	for _, path := range []string{"/v1/spend/models", "/v1/spend/repos"} {
		org.do(t, "owner", http.MethodGet, path+query, -1, nil, 200, nil)
		org.do(t, "mia", http.MethodGet, path+query, -1, nil, 403, nil)
	}
	defaultBudget := map[string]float64{"default_budget_usd": 20}
	org.do(t, "mia", http.MethodPatch, "/v1/spending", -1, defaultBudget, 403, nil)
	org.do(t, "owner", http.MethodPatch, "/v1/spending", -1, defaultBudget, 200, nil)
}

// AN ADMINISTRATOR'S REPORTS TOTAL THE WHOLE ORGANIZATION, as the spend ledger
// and the Factory meter do. The report by repository was still narrowed to the
// repositories the administrator can read, so its total disagreed with theirs.
// What a job they cannot see spent is now counted, unnamed, as other_usd over
// other_jobs, and the report by model counts the same jobs.
func TestAnAdministratorsSpendReportsTotalTheWholeOrganization(t *testing.T) {
	h, clock, g := visibilityFloor(t, map[string]map[string]bool{"priya": {"acme/api": true}})
	priya := signViewer(t, h, g, clock, "priya")
	// The organization keeps who its administrators are in its store.
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.config.Store = st
	if _, err := st.SetPersonRole("priya", roleAdmin, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	h.config.Now = func() time.Time { return time.Date(2026, time.November, 1, 9, 0, 0, 0, time.UTC) }
	day := time.Date(2026, time.October, 3, 10, 0, 0, 0, time.UTC)
	h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{Repos: []factory.Repo{{Name: "acme/api"}, {Name: "acme/payroll"}}, Items: []factory.Item{
			{ID: 1, Repo: "acme/api", State: factory.StateShipped, Stream: &factory.Stream{Started: day, Spent: .5}},
			{ID: 2, Repo: "acme/payroll", State: factory.StateShipped, Stream: &factory.Stream{Started: day, Spent: .25}},
		}}, nil
	}
	read := func(token, path string, out any) string {
		t.Helper()
		w := identityRequest(h, "GET", path+"?from=2026-10-01&to=2026-10-31", "", token, nil)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("GET %s = %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	var whole, partial api.SpendByRepo
	read("floor-secret", "/v1/spend/repos", &whole)
	if len(whole.Repos) != 2 || whole.TotalUSD != .75 || whole.OtherUSD != 0 || whole.OtherJobs != 0 {
		t.Fatalf("the operator's report = %+v, want both repositories and nothing unnamed", whole)
	}
	body := read(priya, "/v1/spend/repos", &partial)
	want := []api.RepoSpend{{Repo: "acme/api", SpentUSD: .5, Jobs: 1}}
	if !reflect.DeepEqual(partial.Repos, want) || partial.OtherUSD != .25 || partial.OtherJobs != 1 || partial.TotalUSD != whole.TotalUSD {
		t.Fatalf("an administrator who reads one repository got %+v, want it named, the rest unnamed and the operator's total", partial)
	}
	if strings.Contains(body, "payroll") {
		t.Fatalf("the report names a repository its reader cannot see: %s", body)
	}
	var models api.SpendByModel
	read(priya, "/v1/spend/models", &models)
	if models.UnknownUSD != whole.TotalUSD {
		t.Fatalf("the administrator's report by model counts %g, want the whole organization's %g", models.UnknownUSD, whole.TotalUSD)
	}
}

// A PHONE'S DAILY SPEND FOLLOWS THE ONE RULE FOR WHAT AN ORGANIZATION SPENDS.
// GET /v1/phone/spend/today totals the same jobs the report by repository
// counts, and that report totals the whole organization because only an
// administrator reaches it. The phone's read is open to every member, so it
// asks the rule itself: an administrator reads the whole organization's day
// (scope "all"), and anyone else reads the day of the jobs that are theirs
// (scope "mine"), however many repositories they can read. Being able to read
// every repository is not a way to read what everybody spent.
func TestAPhonesDailySpendInAnOrganizationFollowsTheSpendReadersRule(t *testing.T) {
	h, clock, g := visibilityFloor(t, map[string]map[string]bool{
		"priya": {"acme/api": true, "acme/web": true},
		"mia":   {"acme/api": true},
	})
	priya := signViewer(t, h, g, clock, "priya")
	mia := signViewer(t, h, g, clock, "mia")
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.config.Store = st
	if _, err := st.SetPersonRole("mia", roleAdmin, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	h.config.Now = func() time.Time { return time.Date(2026, time.November, 1, 9, 0, 0, 0, time.UTC) }
	today := time.Date(2026, time.November, 1, 1, 0, 0, 0, time.UTC)
	h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{Repos: []factory.Repo{{Name: "acme/api"}, {Name: "acme/web"}, {Name: "acme/payroll"}}, Items: []factory.Item{
			{ID: 1, Repo: "acme/api", Starter: "priya", State: factory.StateRunning, Stream: &factory.Stream{Started: today, Spent: .5}},
			{ID: 2, Repo: "acme/web", Starter: "sam", State: factory.StateRunning, Stream: &factory.Stream{Started: today, Spent: 2}},
			{ID: 3, Repo: "acme/payroll", Starter: "sam", State: factory.StateRunning, Stream: &factory.Stream{Started: today, Spent: 4}},
			{ID: 4, Repo: "acme/api", Starter: "priya", State: factory.StateShipped, Stream: &factory.Stream{Started: today.AddDate(0, 0, -1), Spent: 8}},
			// WHOSE A JOB IS, FOR SPEND, IS ONE RULE EVERYWHERE (jobPerson, the
			// ledger's): the person its latest start was made for, else who
			// started it. Being assigned a job somebody else started does not
			// make its spend yours, and assigning yours away does not lose it.
			{ID: 5, Repo: "acme/api", Starter: "sam", Assignee: "priya", State: factory.StateRunning, Stream: &factory.Stream{Started: today, Spent: 1}},
			{ID: 6, Repo: "acme/web", Starter: "priya", Assignee: "sam", State: factory.StateRunning, Stream: &factory.Stream{Started: today, Spent: .25}},
			{ID: 7, Repo: "acme/api", Starter: "priya", StartedBy: &factory.JobStart{By: "sam", How: factory.StartByHand, At: today}, State: factory.StateRunning, Stream: &factory.Stream{Started: today, Spent: .125}},
		}}, nil
	}
	// Every door that says whose a job's spend is agrees with the ledger.
	snap, _ := h.seam.Load()
	for _, it := range snap.Items {
		if want := map[int]string{1: "priya", 2: "sam", 3: "sam", 4: "priya", 5: "sam", 6: "priya", 7: "sam"}[it.ID]; jobPerson(it) != want {
			t.Fatalf("the ledger counts job %d as %q's, want %q", it.ID, jobPerson(it), want)
		}
	}
	for _, tc := range []struct {
		who, token, scope string
		usd               float64
	}{
		{"the operator", "floor-secret", "all", 7.875},
		{"an administrator who reads one repository", mia, "all", 7.875},
		{"a member who reads two repositories", priya, "mine", .75},
	} {
		w := identityRequest(h, "GET", "/v1/phone/spend/today", "", tc.token, nil)
		var got struct {
			TodayUSD float64 `json:"today_usd"`
			Scope    string  `json:"scope"`
			Day      string  `json:"day"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatalf("%s: GET = %d %s", tc.who, w.Code, w.Body)
		}
		if got.TodayUSD != tc.usd || got.Scope != tc.scope || got.Day != "2026-11-01" {
			t.Errorf("%s read %s, want $%g with scope %q", tc.who, w.Body, tc.usd, tc.scope)
		}
		if body := w.Body.String(); strings.Contains(body, "payroll") || strings.Contains(body, "sam") {
			t.Errorf("%s: the answer names a repository or a person: %s", tc.who, body)
		}
	}
	// The phone's report by repository is the organization's report: its
	// administrators' alone, in the rule's one sentence.
	w := identityRequest(h, "GET", "/v1/phone/spend/repos?from=2026-11-01&to=2026-11-01", "", priya, nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), orgSpendReadersOnly) {
		t.Errorf("a member's phone report by repository = %d %s, want 403 in the rule's words", w.Code, w.Body)
	}
}
