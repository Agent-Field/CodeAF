package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestProjectTaskWaitsOnlyNameReadableJobs(t *testing.T) {
	o, ws := repoProject(t)
	path := "/v1/workstreams/" + ws.ID
	var waits []string
	for _, repo := range []string{"acme/api", "personal/tools"} {
		job, err := o.st.Create(factory.Item{Title: "Prepare work", Repo: repo, State: factory.StateNew})
		if err != nil {
			t.Fatal(err)
		}
		o.do(t, "santosh", "PUT", path+"/jobs/"+itoa(job.ID), -1, nil, 200, nil)
		waits = append(waits, factory.JobTaskID(job.ID))
	}
	notes := o.task(t, "santosh", path, api.TaskCreate{Title: "Write notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	waits = append(waits, notes.ID)
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Publish work", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}, WaitingOn: waits})
	for _, tc := range []struct {
		who  string
		want []string
	}{
		{"abir", []string{waits[0], notes.ID}}, {"mia", []string{notes.ID}}, {"santosh", waits},
	} {
		t.Run(tc.who, func(t *testing.T) {
			var list api.WorkstreamTasks
			o.do(t, tc.who, "GET", path+"/tasks", -1, nil, 200, &list)
			if !slices.ContainsFunc(list.Tasks, func(got api.WorkstreamTask) bool { return got.ID == task.ID }) {
				t.Fatal("task list did not include the waiting task")
			}
			var detail api.WorkstreamTask
			o.do(t, tc.who, "GET", path+"/tasks/"+task.ID, -1, nil, 200, &detail)
			for _, got := range append(list.Tasks, detail) {
				if got.ID != task.ID {
					continue
				}
				if !slices.Equal(got.WaitingOn, tc.want) {
					t.Errorf("waiting_on = %v; want %v", got.WaitingOn, tc.want)
				}
				if got.State != factory.TaskUpNext {
					t.Errorf("waiting task state = %q", got.State)
				}
			}
		})
	}
	// A task whose only dependency cannot be read still says why it is waiting.
	alone := o.task(t, "santosh", path, api.TaskCreate{Title: "Finish work", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}, WaitingOn: waits[1:2]})
	var detail api.WorkstreamTask
	o.do(t, "abir", "GET", path+"/tasks/"+alone.ID, -1, nil, 200, &detail)
	var list api.WorkstreamTasks
	o.do(t, "abir", "GET", path+"/tasks", -1, nil, 200, &list)
	for _, got := range append(list.Tasks, detail) {
		if got.ID == alone.ID && (len(got.WaitingOn) != 0 || got.State != factory.TaskUpNext || !strings.Contains(strings.ToLower(got.StateReason), "waiting")) {
			t.Errorf("waiting task = %+v", got)
		}
	}
}

func TestProjectJobWaitsOnlyNameReadableJobs(t *testing.T) {
	o, ws := repoProject(t)
	path := "/v1/workstreams/" + ws.ID
	var ids []int
	for i, repo := range []string{"acme/api", "personal/tools", "acme/api"} {
		item := factory.Item{Title: "Prepare work", Repo: repo, State: factory.StateNew}
		if i == 2 {
			item.State, item.PullRequest = factory.StateShipped, &factory.PullRequest{State: "merged"}
		}
		job, err := o.st.Create(item)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, job.ID)
		o.do(t, "santosh", "PUT", path+"/jobs/"+itoa(job.ID), -1, nil, 200, nil)
	}
	reason := fmt.Sprintf("it waits on job %d to merge", ids[1])
	job, err := o.st.Create(factory.Item{Title: "Publish work", Repo: "acme/api", State: factory.StateNew, WaitsOn: ids,
		Blocked: &factory.JobBlocked{By: factory.BlockedByWaitsOn, Job: ids[1], Reason: reason}})
	if err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", "PUT", path+"/jobs/"+itoa(job.ID), -1, nil, 200, nil)
	for _, who := range []string{"abir", "santosh"} {
		t.Run(who, func(t *testing.T) {
			var detail api.Job
			o.do(t, who, "GET", "/v1/jobs/"+itoa(job.ID), -1, nil, 200, &detail)
			queue := queueAs(t, o.h, o.tokens[who], false)
			if !slices.ContainsFunc(queue.Jobs, func(got api.Job) bool { return got.ID == job.ID }) {
				t.Fatal("queue did not include the waiting job")
			}
			for _, got := range append(queue.Jobs, detail) {
				if got.ID != job.ID {
					continue
				}
				want, waiting := ids, ids[:2]
				if who == "abir" {
					want, waiting = []int{ids[0], ids[2]}, ids[:1]
				}
				if !slices.Equal(got.WaitsOn, want) || !slices.Equal(got.WaitingOn, waiting) {
					t.Errorf("waits_on = %v, waiting_on = %v; want %v, %v", got.WaitsOn, got.WaitingOn, want, waiting)
				}
				if got.Blocked == nil || got.Blocked.By != factory.BlockedByWaitsOn {
					t.Fatalf("waiting block = %+v", got.Blocked)
				}
				if who == "abir" {
					if got.Blocked.Job != 0 || strings.Contains(got.Blocked.Reason, itoa(ids[1])) || !strings.Contains(strings.ToLower(got.Blocked.Reason), "wait") {
						t.Errorf("waiting block = %+v", got.Blocked)
					}
				} else if got.Blocked.Job != ids[1] || got.Blocked.Reason != reason {
					t.Errorf("waiting block = %+v", got.Blocked)
				}
			}
		})
	}
}

func TestProjectMonthlyLimitsOnlyIncludeReadableJobSpend(t *testing.T) {
	o, ws := repoProject(t)
	path := "/v1/workstreams/" + ws.ID
	for i, repo := range []string{"acme/api", "personal/tools"} {
		job, err := o.st.Create(factory.Item{Title: "Project work", Repo: repo, State: factory.StateNew, Stream: &factory.Stream{Spent: float64(i + 1), Started: o.now}})
		if err != nil {
			t.Fatal(err)
		}
		o.do(t, "santosh", "PUT", path+"/jobs/"+itoa(job.ID), -1, nil, 200, nil)
	}
	o.do(t, "santosh", "POST", path+"/spend", -1, api.WorkstreamSpendNew{USD: 0.5, Chat: "notes"}, 200, nil)
	for _, tc := range []struct {
		who  string
		jobs float64
	}{{"abir", 1}, {"mia", 0}, {"santosh", 3}} {
		t.Run(tc.who, func(t *testing.T) {
			var got api.ScopeLimit
			o.do(t, tc.who, "GET", path+"/limits", -1, nil, 200, &got)
			if got.Split == nil || got.Split.JobsUSD != tc.jobs || got.Split.ChatsUSD != 0.5 || got.SpentUSD != tc.jobs+0.5 {
				t.Errorf("monthly limits = %+v, split = %+v; want jobs %v and total %v", got, got.Split, tc.jobs, tc.jobs+0.5)
			}
		})
	}
}

func projectViewerReplay(t *testing.T, h *Handler, token string) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest("GET", "/v1/events", nil).WithContext(ctx)
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Last-Event-ID", "expired")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("events: %d %s", w.Code, w.Body)
	}
	return w.Body.String()
}

func TestSoloProjectEventsKeepRetainedRepositories(t *testing.T) {
	f := peopleV2Setup(t, api.FactorySolo)
	g := &scriptGitHub{t: t, login: "owner", allow: map[string]map[string]bool{"owner": {}}}
	f.h.config.GitHubClientID, f.h.config.GitHubHTTPClient = "client", g.client()
	token := signInHandle(t, f.h, nil, &f.now, "owner", "operator-secret")
	var ws api.Workstream
	f.request(t, "POST", "/v1/workstreams", "operator-secret", api.WorkstreamNew{Name: "My project", Owner: &api.WorkstreamOwner{Kind: "person", ID: "owner"}}, 201, &ws)
	job, err := f.st.Create(factory.Item{Title: "Retained work", Repo: "personal/tools", State: factory.StateNew, Stream: &factory.Stream{Spent: 2, Started: f.now}})
	if err != nil {
		t.Fatal(err)
	}
	f.request(t, "PUT", "/v1/workstreams/"+ws.ID+"/jobs/"+itoa(job.ID), "operator-secret", nil, 200, nil)
	stored, ok, err := f.st.Workstream(ws.ID)
	if err != nil || !ok {
		t.Fatalf("project: %v", err)
	}
	tid := factory.JobTaskID(job.ID)
	f.h.publishWorkstreamPart(stored, api.PartTasks, tid, "owner", 0, false)
	f.h.publishTaskWork(taskRunKey{ws: ws.ID, task: tid}, api.TaskWorkEvent{Entry: &api.AgentEntry{Kind: api.AgentEntryNote, Text: "Working"}})
	var detail api.Workstream
	f.request(t, "GET", "/v1/workstreams/"+ws.ID, token, nil, 200, &detail)
	if !slices.Contains(detail.Jobs, job.ID) {
		t.Fatalf("project jobs = %v", detail.Jobs)
	}
	var limits api.ScopeLimit
	f.request(t, "GET", "/v1/workstreams/"+ws.ID+"/limits", token, nil, 200, &limits)
	if limits.Split == nil || limits.Split.JobsUSD != 2 || limits.SpentUSD != 2 {
		t.Errorf("solo monthly limits = %+v, split = %+v", limits, limits.Split)
	}
	// Resolve the repository answer before canceling the finite replay request.
	queueAs(t, f.h, token, false)
	var got []string
	for _, block := range strings.Split(projectViewerReplay(t, f.h, token), "\n\n") {
		_, data, found := strings.Cut(block, "\ndata: ")
		if !found {
			continue
		}
		if strings.Contains(block, "event: "+api.EventWorkstreamChanged+"\n") {
			var e api.WorkstreamEvent
			if err := json.Unmarshal([]byte(data), &e); err != nil {
				t.Fatal(err)
			}
			if e.Part == api.PartJobs || e.Part == api.PartTasks {
				got = append(got, e.Part+":"+e.PartID)
			}
		}
		if strings.Contains(block, "event: "+api.EventTaskWork+"\n") {
			got = append(got, "work:"+tid)
		}
	}
	want := []string{api.PartJobs + ":" + itoa(job.ID), api.PartTasks + ":" + tid, "work:" + tid}
	if !slices.Equal(got, want) {
		t.Errorf("project events = %v; want %v", got, want)
	}
}

func TestProjectJobActivityReusesMembershipPerBatch(t *testing.T) {
	o, ws, _ := projectJobChanges(t)
	for _, path := range []string{"/v1/workstreams/" + ws.ID + "/activity", "/v1/audit", "/v1/activity", "/v1/events"} {
		t.Run(path, func(t *testing.T) {
			o.floor(t, "abir")
			counts := countStoreReads(func() {
				if path == "/v1/events" {
					projectViewerReplay(t, o.h, o.tokens["abir"])
				} else {
					o.do(t, "abir", "GET", path, -1, nil, 200, nil)
				}
			}, "JobWorkstreams")
			cap := 2 // The audit and organization filters may each read membership once.
			if path == "/v1/events" || strings.Contains(path, "/workstreams/") {
				cap = 1
			}
			if counts["JobWorkstreams"] > cap {
				t.Errorf("membership reads = %d; want at most %d per batch", counts["JobWorkstreams"], cap)
			}
		})
	}
}
