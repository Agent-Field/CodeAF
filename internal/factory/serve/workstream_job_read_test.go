package serve

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

func repoProject(t *testing.T) (*wsOrg, api.Workstream) {
	t.Helper()
	f := peopleV2Setup(t, api.FactoryTeam)
	g := &scriptGitHub{t: t, allow: map[string]map[string]bool{
		"santosh": {"acme/api": true, "personal/tools": true},
		"abir":    {"acme/api": true},
		"mia":     {},
	}}
	f.h.config.GitHubClientID, f.h.config.GitHubHTTPClient = "client", g.client()
	o := &wsOrg{peopleV2Fixture: f, tokens: map[string]string{}}
	for _, who := range []string{"santosh", "abir", "mia"} {
		row, err := tokens.Mint()
		if err != nil {
			t.Fatal(err)
		}
		if err := tokens.Add(f.cfg.TokensPath, row); err != nil {
			t.Fatal(err)
		}
		g.login = who
		o.tokens[who] = signInHandle(t, f.h, nil, &f.now, who, row.Token)
	}
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Shared project"})
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "view"}, {Kind: "person", ID: "mia", Role: "view"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	return o, ws
}

func projectJobChanges(t *testing.T) (*wsOrg, api.Workstream, []factory.Item) {
	t.Helper()
	o, ws := repoProject(t)
	var jobs []factory.Item
	for _, repo := range []string{"acme/api", "personal/tools"} {
		it, err := o.st.Create(factory.Item{Title: "Project work", Repo: repo, State: factory.StateNew})
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, it)
		path := "/v1/workstreams/" + ws.ID
		o.do(t, "santosh", "PUT", path+"/jobs/"+itoa(it.ID), -1, nil, 200, nil)
		var task api.WorkstreamTask
		o.do(t, "santosh", "GET", path+"/tasks/"+factory.JobTaskID(it.ID), -1, nil, 200, &task)
		o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]any{"due": "2026-10-20"}, 200, nil)
		after := it
		after.State = factory.StateNeedsYou
		o.h.JobWritten(it, after)
		o.h.publishTaskWork(taskRunKey{ws: ws.ID, task: task.ID}, api.TaskWorkEvent{Entry: &api.AgentEntry{Kind: api.AgentEntryNote, Text: "Working"}})
		o.do(t, "santosh", "DELETE", path+"/jobs/"+itoa(it.ID), -1, nil, 200, nil)
	}
	return o, ws, jobs
}

func TestProjectJobActivityOnlyIncludesReadableRepositories(t *testing.T) {
	o, ws, jobs := projectJobChanges(t)
	for _, who := range []string{"abir", "mia", "santosh"} {
		for _, path := range []string{"/v1/workstreams/" + ws.ID + "/activity", "/v1/audit", "/v1/activity"} {
			t.Run(who+path, func(t *testing.T) {
				var out struct{ Events []record.Event }
				o.do(t, who, "GET", path, -1, nil, 200, &out)
				var got []string
				for _, e := range out.Events {
					if e.Object == "workstream:"+ws.ID && (e.Verb == "added job" || e.Verb == "removed job" || e.Verb == "changed task") {
						got = append(got, e.Verb+" "+e.Detail)
					}
				}
				var want []string
				for i, job := range jobs {
					if who == "mia" || who == "abir" && i == 1 {
						continue
					}
					want = append(want, "added job job "+itoa(job.ID), "changed task "+factory.JobTaskID(job.ID), "removed job job "+itoa(job.ID))
				}
				if !slices.Equal(got, want) {
					t.Errorf("activity = %v; want %v", got, want)
				}
			})
		}
	}
	var latest struct{ Events []record.Event }
	o.do(t, "abir", "GET", "/v1/workstreams/"+ws.ID+"/activity?limit=1", -1, nil, 200, &latest)
	if len(latest.Events) != 1 || latest.Events[0].Verb != "removed job" || latest.Events[0].Detail != "job "+itoa(jobs[0].ID) {
		t.Errorf("latest readable activity = %+v", latest.Events)
	}
}

func TestProjectJobEventsOnlyIncludeReadableRepositories(t *testing.T) {
	o, ws, jobs := projectJobChanges(t)
	// A project task with no job remains readable by every project member.
	var task api.WorkstreamTask
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/tasks", -1,
		api.TaskCreate{Title: "Write notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}}, 201, &task)
	o.h.publishTaskWork(taskRunKey{ws: ws.ID, task: task.ID}, api.TaskWorkEvent{Entry: &api.AgentEntry{Kind: api.AgentEntryNote, Text: "Notes"}})
	// A job no longer in the store cannot be read, even by a repository reader.
	stored, ok, err := o.st.Workstream(ws.ID)
	if err != nil || !ok {
		t.Fatalf("project: %v", err)
	}
	o.h.publishWorkstreamPart(stored, api.PartTasks, "job:999999", "santosh", 0, false)
	o.h.publishWorkstreamPart(stored, api.PartJobs, "999999", "santosh", 0, false)
	o.h.publishTaskWork(taskRunKey{ws: ws.ID, task: "job:999999"}, api.TaskWorkEvent{Entry: &api.AgentEntry{Kind: api.AgentEntryNote, Text: "Working"}})
	for _, who := range []string{"abir", "mia", "santosh"} {
		t.Run(who, func(t *testing.T) {
			// Resolve repository access before the finite replay request is canceled.
			o.floor(t, who)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			r := httptest.NewRequest("GET", "/v1/events", nil).WithContext(ctx)
			r.RemoteAddr = "192.0.2.1:1234"
			r.Header.Set("Authorization", "Bearer "+o.tokens[who])
			r.Header.Set("Last-Event-ID", "expired")
			w := httptest.NewRecorder()
			o.h.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Fatalf("events: %d %s", w.Code, w.Body)
			}
			var jobParts, taskParts, work, activity []string
			for _, block := range strings.Split(w.Body.String(), "\n\n") {
				_, data, found := strings.Cut(block, "\ndata: ")
				if !found {
					continue
				}
				switch {
				case strings.Contains(block, "event: "+api.EventWorkstreamChanged+"\n"):
					var e api.WorkstreamEvent
					if err := json.Unmarshal([]byte(data), &e); err != nil {
						t.Fatal(err)
					}
					if e.Part == api.PartJobs {
						jobParts = append(jobParts, e.PartID)
					}
					if e.Part == api.PartTasks {
						taskParts = append(taskParts, e.PartID)
					}
				case strings.Contains(block, "event: "+api.EventTaskWork+"\n"):
					var e api.TaskWorkEvent
					if err := json.Unmarshal([]byte(data), &e); err != nil {
						t.Fatal(err)
					}
					work = append(work, e.Task)
				case strings.Contains(block, "event: activity\n"):
					var e record.Event
					if err := json.Unmarshal([]byte(data), &e); err != nil {
						t.Fatal(err)
					}
					if e.Verb == "added job" || e.Verb == "removed job" || e.Verb == "changed task" {
						activity = append(activity, e.Detail)
					}
				}
			}
			var wantJobs, wantTasks, wantWork, wantActivity []string
			for i, job := range jobs {
				if who == "mia" || who == "abir" && i == 1 {
					continue
				}
				id, tid := itoa(job.ID), factory.JobTaskID(job.ID)
				wantJobs = append(wantJobs, id, id)
				wantTasks = append(wantTasks, tid, tid)
				wantWork = append(wantWork, tid)
				wantActivity = append(wantActivity, "job "+id, tid, "job "+id)
			}
			wantTasks, wantWork = append(wantTasks, task.ID), append(wantWork, task.ID)
			for _, check := range []struct {
				name      string
				got, want []string
			}{
				{"jobs", jobParts, wantJobs}, {"tasks", taskParts, wantTasks}, {"work", work, wantWork}, {"activity", activity, wantActivity},
			} {
				if !slices.Equal(check.got, check.want) {
					t.Errorf("%s events = %v; want %v", check.name, check.got, check.want)
				}
			}
		})
	}
}

func TestProjectJobReadsOnlyIncludeReadableRepositories(t *testing.T) {
	o, ws := repoProject(t)
	var jobs []factory.Item
	for i, repo := range []string{"acme/api", "acme/api", "personal/tools", "personal/tools"} {
		it := factory.Item{Title: "Project work", Repo: repo, State: factory.StateNeedsYou, PolicyGroup: ws.ID,
			PolicyRun: "waiting", Stream: &factory.Stream{Spent: float64(i + 1)}}
		if i%2 == 0 {
			it.State, it.PolicyRun = factory.StateShipped, "mixed"
			it.PullRequest = &factory.PullRequest{State: "merged"}
		}
		job, err := o.st.Create(it)
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, job)
		// The last job belongs through its policy group alone.
		if i < 3 {
			o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/jobs/"+itoa(job.ID), -1, nil, 200, nil)
		}
	}
	o.do(t, "santosh", "PUT", "/v1/policy", -1, api.PolicyPut{Group: ws.ID, Allowances: []factory.Allowance{
		{ID: "mixed", Jobs: []int{jobs[0].ID, jobs[2].ID}, CapUSD: 100, EndsAt: o.now.Add(time.Hour).Format(time.RFC3339)},
		{ID: "waiting", Jobs: []int{jobs[1].ID, jobs[3].ID}, CapUSD: 100, EndsAt: o.now.Add(time.Hour).Format(time.RFC3339)},
	}}, 200, nil)
	for _, tc := range []struct {
		who                  string
		total, merged, needs int
		jobs                 []int
		allowanceJobs        [][]int
		spent                []float64
	}{
		{"abir", 2, 1, 1, []int{jobs[0].ID, jobs[1].ID}, [][]int{{jobs[0].ID}, {jobs[1].ID}}, []float64{1, 2}},
		{"mia", 0, 0, 0, []int{}, [][]int{{}, {}}, []float64{0, 0}},
		{"santosh", 4, 2, 2, []int{jobs[0].ID, jobs[1].ID, jobs[2].ID}, [][]int{{jobs[0].ID, jobs[2].ID}, {jobs[1].ID, jobs[3].ID}}, []float64{4, 6}},
	} {
		t.Run(tc.who, func(t *testing.T) {
			var detail api.Workstream
			o.do(t, tc.who, "GET", "/v1/workstreams/"+ws.ID, -1, nil, 200, &detail)
			var list api.WorkstreamList
			o.do(t, tc.who, "GET", "/v1/workstreams", -1, nil, 200, &list)
			if len(list.Workstreams) != 1 {
				t.Fatalf("projects = %+v", list.Workstreams)
			}
			for _, summary := range []api.WorkstreamSummary{detail.WorkstreamSummary, list.Workstreams[0]} {
				if summary.Total != tc.total || summary.Merged != tc.merged || summary.NeedsYou != tc.needs {
					t.Errorf("counts = %d/%d/%d; want %d/%d/%d", summary.Total, summary.Merged, summary.NeedsYou, tc.total, tc.merged, tc.needs)
				}
			}
			if detail.Jobs == nil || !slices.Equal(detail.Jobs, tc.jobs) {
				t.Errorf("jobs = %v; want %v", detail.Jobs, tc.jobs)
			}
			var policy api.Policy
			o.do(t, tc.who, "GET", "/v1/policy?group="+ws.ID, -1, nil, 200, &policy)
			for _, allowances := range [][]api.PolicyAllowance{detail.GoAheads, policy.Allowances} {
				if len(allowances) != 2 {
					t.Fatalf("allowances = %+v", allowances)
				}
				for i, a := range allowances {
					if !slices.Equal(a.Jobs, tc.allowanceJobs[i]) || a.SpentUSD != tc.spent[i] {
						t.Errorf("allowance %s = jobs %v, spent %v; want %v, %v", a.ID, a.Jobs, a.SpentUSD, tc.allowanceJobs[i], tc.spent[i])
					}
				}
			}
			if policy.SpentUSD != tc.spent[0]+tc.spent[1] {
				t.Errorf("policy spent = %v; want %v", policy.SpentUSD, tc.spent[0]+tc.spent[1])
			}
		})
	}
}

func TestSoloProjectJobReadsKeepAllRepositories(t *testing.T) {
	f := peopleV2Setup(t, api.FactorySolo)
	var ws api.Workstream
	f.request(t, "POST", "/v1/workstreams", "operator-secret", api.WorkstreamNew{Name: "My project", Owner: &api.WorkstreamOwner{Kind: "person", ID: "owner"}}, 201, &ws)
	var ids []int
	for _, repo := range []string{"acme/api", "personal/tools"} {
		job, err := f.st.Create(factory.Item{Title: "My work", Repo: repo, State: factory.StateNeedsYou,
			PolicyGroup: ws.ID, PolicyRun: "go", Stream: &factory.Stream{Spent: 2}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, job.ID)
		f.request(t, "PUT", "/v1/workstreams/"+ws.ID+"/jobs/"+itoa(job.ID), "operator-secret", nil, 200, nil)
	}
	f.request(t, "PUT", "/v1/policy", "operator-secret", api.PolicyPut{Group: ws.ID, Allowances: []factory.Allowance{
		{ID: "go", Jobs: ids, CapUSD: 100, EndsAt: f.now.Add(time.Hour).Format(time.RFC3339)},
	}}, 200, nil)
	f.request(t, "GET", "/v1/workstreams/"+ws.ID, "operator-secret", nil, 200, &ws)
	var list api.WorkstreamList
	f.request(t, "GET", "/v1/workstreams", "operator-secret", nil, 200, &list)
	if len(list.Workstreams) != 1 {
		t.Fatalf("projects = %+v", list.Workstreams)
	}
	for _, summary := range []api.WorkstreamSummary{ws.WorkstreamSummary, list.Workstreams[0]} {
		if summary.Total != 2 || summary.Merged != 0 || summary.NeedsYou != 2 {
			t.Errorf("counts = %+v", summary)
		}
	}
	if !slices.Equal(ws.Jobs, ids) {
		t.Errorf("jobs = %v; want %v", ws.Jobs, ids)
	}
	var policy api.Policy
	f.request(t, "GET", "/v1/policy?group="+ws.ID, "operator-secret", nil, 200, &policy)
	for _, allowances := range [][]api.PolicyAllowance{ws.GoAheads, policy.Allowances} {
		if len(allowances) != 1 || !slices.Equal(allowances[0].Jobs, ids) || allowances[0].SpentUSD != 4 {
			t.Errorf("allowances = %+v", allowances)
		}
	}
	if policy.SpentUSD != 4 {
		t.Errorf("policy spent = %v; want 4", policy.SpentUSD)
	}
}
