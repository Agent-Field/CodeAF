package serve

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestAfiBriefConfigureRequiresViewerQuoteAndCurrentRevision(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	const base = "/v1/afi/brief"
	body := map[string]any{
		"space": "org", "timezone": "UTC", "daily_cap_usd": 0.1,
		"morning": "08:00", "notes_per_day": 1,
	}
	o.do(t, "santosh", "PUT", base+"/configure", 0, body, 409, nil)
	o.h.config.AfiBriefPrice = func(_ context.Context, _, model string) (factory.AfiPrice, error) {
		return factory.AfiPrice{Prompt: 0.1, Completion: 0.2}, nil
	}
	o.h.config.AfiBriefModel = func() string { return "vendor/picked" }
	var quote factory.AfiBriefQuote
	o.do(t, "santosh", "POST", base+"/quote", 0, body, 200, &quote)
	body["quote_id"] = quote.ID
	o.do(t, "abir", "PUT", base+"/configure", 0, body, 409, nil)
	body["morning"] = "09:00"
	o.do(t, "santosh", "PUT", base+"/configure", 0, body, 409, nil)
	body["morning"] = "08:00"
	o.do(t, "santosh", "PUT", base+"/configure", 0, body, 200, nil)
	o.do(t, "santosh", "PUT", base+"/configure", 0, body, 412, nil)
	delete(body, "quote_id")
	o.do(t, "santosh", "POST", base+"/quote", 1, body, 200, &quote)
	body["quote_id"] = quote.ID
	o.now = quote.ExpiresAt
	o.do(t, "santosh", "PUT", base+"/configure", 1, body, 409, nil)
}

func TestAfiTodayRetainsRecordedCountsAndIsPrivate(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.task(t, "santosh", path, api.TaskCreate{Title: "Recorded task", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	if err := o.st.SetRepos([]string{"acme/api"}); err != nil {
		t.Fatal(err)
	}
	job, err := o.st.Create(factory.Item{Repo: "acme/api", Title: "Scheduled Factory job", State: factory.StateRunning, Assignee: "santosh"})
	if err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", "PUT", path+"/jobs/"+strconv.Itoa(job.ID), -1, nil, 200, nil)
	model := "vendor/picked"
	o.h.config.AfiBriefPrice = func(context.Context, string, string) (factory.AfiPrice, error) {
		return factory.AfiPrice{Prompt: 0.1, Completion: 0.2}, nil
	}
	o.h.config.AfiBriefModel = func() string { return model }
	calls := 0
	run := func(_ context.Context, _, selected, input string, _ factory.AfiPrice) (string, float64, error) {
		calls++
		if selected != model || !strings.Contains(input, "Recorded task") {
			t.Fatalf("brief model=%s input=%s", selected, input)
		}
		return "One task is up next.", 0.0001, nil
	}
	if _, err := o.st.SetOrgKey(modelsource.DefaultID, "fixture", "santosh", ""); err != nil {
		t.Fatal(err)
	}
	const base = "/v1/afi/brief"
	body := map[string]any{"space": "org", "timezone": "UTC", "daily_cap_usd": 0.0015, "write_through_day": true, "notes_per_day": 2}
	var quote factory.AfiBriefQuote
	o.do(t, "santosh", "POST", base+"/quote", 0, body, 200, &quote)
	body["quote_id"] = quote.ID
	o.do(t, "santosh", "PUT", base+"/configure", 0, body, 200, nil)
	o.h.config.AfiBriefRun = run
	o.now = quote.NextRun.Add(time.Second)
	o.h.runAfi(t.Context(), o.now)
	o.now = o.now.Add(time.Hour)
	o.h.runAfi(t.Context(), o.now)
	if calls != 1 {
		t.Fatalf("calls=%d after unchanged input", calls)
	}
	day := o.now.UTC().Format(time.DateOnly)
	today := "/v1/afi/today/" + day + "?space=org&timezone=UTC"
	o.task(t, "santosh", path, api.TaskCreate{Title: "Later task", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	var snapshot factory.AfiToday
	o.do(t, "santosh", "GET", today, -1, nil, 200, &snapshot)
	if len(snapshot.Entries) != 1 || snapshot.Counts[factory.TaskUpNext] != 1 || snapshot.Entries[0].Model != model ||
		len(snapshot.Jobs) != 1 || snapshot.Jobs[0].Job != job.ID {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	o.do(t, "abir", "GET", today, -1, nil, 404, nil)
	o.now = o.now.Add(time.Hour)
	o.h.runAfi(t.Context(), o.now)
	if calls != 1 {
		t.Fatalf("calls=%d after a second reservation would exceed the daily cap", calls)
	}
	o.now = quote.ExpiresAt
	o.h.runAfi(t.Context(), o.now)
	if calls != 1 {
		t.Fatalf("calls=%d after approval expired", calls)
	}
}

func TestAfiSourcesRejectsOutsideRepositoriesAndStaleRevision(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	if err := o.st.SetRepos([]string{"acme/api"}); err != nil {
		t.Fatal(err)
	}
	const path = "/v1/afi/sources/configure"
	body := map[string]any{"space": "org", "source": "github", "watch": true, "repositories": []string{"outside/private"}, "mention_filters": []string{"santosh"}}
	o.do(t, "santosh", "PUT", path, 0, body, 404, nil)
	body["repositories"] = []string{"acme/api"}
	o.do(t, "santosh", "PUT", path, 0, body, 200, nil)
	o.do(t, "santosh", "PUT", path, 0, body, 412, nil)
	o.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" || r.URL.Path != "/search/issues" ||
			r.URL.Query().Get("q") != "repo:acme/api mentions:santosh" || r.Header.Get("Authorization") == "" {
			t.Fatal("snapshot used an unexpected GitHub request")
		}
		body := `{"total_count":2,"items":[{"number":7,"repository_url":"https://api.github.com/repos/acme/api"},{"number":8,"repository_url":"https://api.github.com/repos/elsewhere/private"}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	var sources struct {
		Sources []factory.AfiSource `json:"sources"`
	}
	o.do(t, "santosh", "GET", "/v1/afi/sources/snapshot?space=org", -1, nil, 200, &sources)
	github := sources.Sources[0]
	if github.SyncedAt.IsZero() || len(github.Mentions) != 1 || github.Mentions[0].Number != 7 {
		t.Fatalf("GitHub snapshot=%+v", github)
	}
	sources.Sources = nil
	o.do(t, "abir", "GET", "/v1/afi/sources?space=org", -1, nil, 200, &sources)
	for _, source := range sources.Sources {
		if source.Watch || len(source.Repositories) != 0 {
			t.Fatalf("another viewer's source settings leaked: %+v", source)
		}
	}
}

func TestAfiTodayCaptureRequiresAnUnusedViewerQuoteAndCurrentRevision(t *testing.T) {
	o, path := taskOrg(t, "edit")
	o.task(t, "santosh", path, api.TaskCreate{Title: "Captured task", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	job, err := o.st.Create(factory.Item{Repo: "acme/api", Title: "Captured job", State: factory.StateRunning, Assignee: "santosh"})
	if err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", "PUT", path+"/jobs/"+strconv.Itoa(job.ID), -1, nil, 200, nil)
	date := o.now.UTC().Format(time.DateOnly)
	body := map[string]any{"space": "org", "timezone": "UTC", "date": date}
	const base = "/v1/afi/today"
	o.do(t, "santosh", "POST", base+"/capture", 0, body, 409, nil)
	var quote struct {
		ID string `json:"quote_id"`
	}
	o.do(t, "santosh", "POST", base+"/quote", 0, body, 200, &quote)
	body["quote_id"] = quote.ID
	o.do(t, "abir", "POST", base+"/capture", 0, body, 409, nil)
	o.do(t, "santosh", "POST", base+"/capture", 1, body, 412, nil)
	var snapshot factory.AfiToday
	o.do(t, "santosh", "POST", base+"/capture", 0, body, 200, &snapshot)
	if snapshot.Counts[factory.TaskUpNext] != 1 || snapshot.Counts[factory.TaskRunning] != 1 ||
		len(snapshot.Jobs) != 1 || snapshot.Jobs[0].Job != job.ID {
		t.Fatalf("counts = %v, jobs = %+v", snapshot.Counts, snapshot.Jobs)
	}
	o.do(t, "santosh", "POST", base+"/capture", 0, body, 412, nil)
	o.do(t, "santosh", "POST", base+"/capture", 1, body, 409, nil)
	o.do(t, "abir", "GET", base+"/"+date+"?space=org&timezone=UTC", -1, nil, 404, nil)
}

func TestAfiUnsettledOrOverrunQuoteKeepsDebitAndStopsSchedule(t *testing.T) {
	tests := []struct {
		name           string
		reportedFactor float64
		debitFactor    float64
		err            error
		overrun        bool
	}{
		{
			name:           "overrun",
			reportedFactor: 10,
			debitFactor:    10,
			err:            errors.New("provider overrun"),
			overrun:        true,
		},
		{
			name:           "unconfirmed",
			reportedFactor: -1,
			debitFactor:    1,
			err:            provider.ErrQuoteUnconfirmed,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o, path := taskOrg(t, "edit")
			o.task(t, "santosh", path, api.TaskCreate{Title: "First saved task", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
			o.h.config.AfiBriefModel = func() string { return "vendor/picked" }
			o.h.config.AfiBriefPrice = func(context.Context, string, string) (factory.AfiPrice, error) {
				return factory.AfiPrice{Prompt: 0.1, Completion: 0.2}, nil
			}
			if _, err := o.st.SetOrgKey(modelsource.DefaultID, "fixture", "santosh", ""); err != nil {
				t.Fatal(err)
			}
			body := map[string]any{"space": "org", "timezone": "UTC", "daily_cap_usd": 1, "write_through_day": true, "notes_per_day": 3}
			var quote factory.AfiBriefQuote
			const base = "/v1/afi/brief"
			o.do(t, "santosh", "POST", base+"/quote", 0, body, 200, &quote)
			body["quote_id"] = quote.ID
			o.do(t, "santosh", "PUT", base+"/configure", 0, body, 200, nil)
			calls := 0
			o.h.config.AfiBriefRun = func(_ context.Context, _, _, _ string, price factory.AfiPrice) (string, float64, error) {
				calls++
				return "discard this brief", tc.reportedFactor * price.RunUSD, tc.err
			}
			o.now = quote.NextRun.Add(time.Second)
			o.h.runAfi(t.Context(), o.now)
			all, err := o.st.AfiViewers()
			if err != nil {
				t.Fatal(err)
			}
			row := all["santosh"]
			if len(row.Debits) != 1 || row.Debits[0].USD != tc.debitFactor*quote.RunUSD ||
				(row.Debits[0].Overrun != nil) != tc.overrun || (row.Brief.Quote.Overrun != nil) != tc.overrun {
				t.Fatalf("stored settlement: %+v", row)
			}
			var shown factory.AfiBriefQuote
			o.do(t, "santosh", "GET", base+"?space=org", -1, nil, 200, &shown)
			if !shown.NextRun.IsZero() || (shown.Overrun != nil) != tc.overrun {
				t.Fatalf("held quote still advertises a run or lost its overrun: %+v", shown)
			}
			o.task(t, "santosh", path, api.TaskCreate{Title: "New input", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
			o.now = o.now.Add(time.Hour)
			o.h.runAfi(t.Context(), o.now)
			if calls != 1 {
				t.Fatalf("held quote made %d calls", calls)
			}
		})
	}
}

func TestAfiTodayCaptureCannotRevealAnEarlierBriefAfterAccessLoss(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	date := o.now.UTC().Format(time.DateOnly)
	if err := o.st.EditAfi("santosh", func(state *store.AfiViewer) error {
		state.Today = map[string]factory.AfiToday{
			"UTC:" + date: {Space: "org", Timezone: "UTC", Date: date, Rev: 1, Entries: []factory.AfiBriefEntry{{
				Paragraphs: []string{"historical private content"},
				References: []factory.AfiReference{{Workstream: "no-longer-visible", ID: "task"}},
			}}},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	const base = "/v1/afi/today"
	body := map[string]string{"space": "org", "timezone": "UTC", "date": date}
	o.do(t, "santosh", "GET", base+"/"+date+"?space=org&timezone=UTC", -1, nil, 404, nil)
	var quote factory.AfiCaptureQuote
	o.do(t, "santosh", "POST", base+"/quote", 1, body, 200, &quote)
	body["quote_id"] = quote.ID
	o.do(t, "santosh", "POST", base+"/capture", 1, body, 404, nil)
}
