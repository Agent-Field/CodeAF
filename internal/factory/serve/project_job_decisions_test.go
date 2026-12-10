package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/modelsource"
)

func projectJobAsks(t *testing.T) (*wsOrg, api.Workstream, []api.WorkstreamTask) {
	t.Helper()
	o, ws := repoProject(t)
	path := "/v1/workstreams/" + ws.ID
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}, {Kind: "person", ID: "mia", Role: "edit"}}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	var tasks []api.WorkstreamTask
	for i, repo := range []string{"acme/api", "personal/tools"} {
		job, err := o.st.Create(factory.Item{Title: fmt.Sprintf("Prepare release %d", i), Repo: repo, State: factory.StateNeedsYou})
		if err != nil {
			t.Fatal(err)
		}
		o.do(t, "santosh", "PUT", path+"/jobs/"+itoa(job.ID), -1, nil, 200, nil)
		var task api.WorkstreamTask
		o.do(t, "santosh", "GET", path+"/tasks/"+factory.JobTaskID(job.ID), -1, nil, 200, &task)
		o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]any{"add_ask": map[string]any{"title": fmt.Sprintf("Publish release %d?", i), "decider": map[string]string{"id": "abir"}}}, 200, &task)
		tasks = append(tasks, task)
	}
	return o, ws, tasks
}

func TestProjectJobViewsOnlyAppearForReadableJobs(t *testing.T) {
	o, ws, tasks := projectJobAsks(t)
	path := "/v1/workstreams/" + ws.ID
	for _, task := range tasks {
		o.do(t, "santosh", "POST", path+"/tasks/"+task.ID+"/view", -1, api.TaskViewSet{Ask: task.Asks[0].ID, Text: "Ready to publish"}, 200, nil)
	}
	for _, who := range []string{"abir", "mia", "santosh"} {
		var want []string
		for i, task := range tasks {
			if who == "santosh" || who == "abir" && i == 0 {
				want = append(want, task.ID)
			}
		}
		for _, route := range []string{path + "/activity", "/v1/audit", "/v1/activity", "/v1/events"} {
			t.Run(who+route, func(t *testing.T) {
				var events []record.Event
				if route == "/v1/events" {
					o.floor(t, who)
					for _, block := range strings.Split(projectViewerReplay(t, o.h, o.tokens[who]), "\n\n") {
						if !strings.Contains(block, "event: activity\n") {
							continue
						}
						_, data, ok := strings.Cut(block, "\ndata: ")
						if !ok {
							continue
						}
						var event record.Event
						if err := json.Unmarshal([]byte(data), &event); err != nil {
							t.Fatal(err)
						}
						events = append(events, event)
					}
				} else {
					var out struct{ Events []record.Event }
					o.do(t, who, "GET", route, -1, nil, 200, &out)
					events = out.Events
				}
				var got []string
				for _, event := range events {
					if event.Verb == "added a view" {
						got = append(got, event.Detail)
					}
				}
				if !slices.Equal(got, want) {
					t.Errorf("views = %v; want %v", got, want)
				}
			})
		}
	}
}

func TestProjectAddViewOnlyNamesReadableDependencies(t *testing.T) {
	o, ws, tasks := projectJobAsks(t)
	path := "/v1/workstreams/" + ws.ID
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}, {Kind: "person", ID: "mia", Role: "edit"}}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	waits := []string{tasks[0].ID, tasks[1].ID}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Publish notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}, WaitingOn: waits})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]any{"add_ask": map[string]any{"title": "Publish the notes?", "decider": map[string]string{"id": "mia"}}}, 200, &task)
	for _, who := range []string{"abir", "santosh"} {
		t.Run(who, func(t *testing.T) {
			var got api.WorkstreamTask
			o.do(t, who, "POST", path+"/tasks/"+task.ID+"/view", -1, api.TaskViewSet{Ask: task.Asks[0].ID, Text: "Ready"}, 200, &got)
			want := waits
			if who == "abir" {
				want = waits[:1]
			}
			if !slices.Equal(got.WaitingOn, want) {
				t.Errorf("waiting_on = %v; want %v", got.WaitingOn, want)
			}
			if got.Title != task.Title || got.State != factory.TaskNeeds || len(got.Asks[0].Views) == 0 {
				t.Errorf("view response = %+v", got)
			}
		})
	}
}

func TestProjectDecisionsOnlyDescribeReadableJobs(t *testing.T) {
	o, ws, tasks := projectJobAsks(t)
	path := "/v1/workstreams/" + ws.ID
	// Both repositories are readable when the answers are kept.
	original := o.h.config.GitHubHTTPClient
	g := &scriptGitHub{t: t, allow: map[string]map[string]bool{"abir": {"acme/api": true, "personal/tools": true}}}
	o.h.config.GitHubHTTPClient = g.client()
	o.h.viewer.mu.Lock()
	clear(o.h.viewer.grants)
	o.h.viewer.mu.Unlock()
	for _, task := range tasks {
		o.do(t, "abir", "POST", path+"/tasks/"+task.ID+"/answer", -1, api.TaskAnswer{Ask: task.Asks[0].ID, Option: "yes"}, 200, nil)
	}
	o.h.config.GitHubHTTPClient = original
	o.h.viewer.mu.Lock()
	clear(o.h.viewer.grants)
	o.h.viewer.mu.Unlock()
	ordinary := o.task(t, "santosh", path, api.TaskCreate{Title: "Write notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+ordinary.ID, ordinary.Rev, map[string]any{"add_ask": map[string]any{"title": "Write the notes?", "decider": map[string]string{"id": "abir"}}}, 200, &ordinary)
	o.do(t, "abir", "POST", path+"/tasks/"+ordinary.ID+"/answer", -1, api.TaskAnswer{Ask: ordinary.Asks[0].ID, Option: "yes"}, 200, nil)
	var full api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &full)
	if len(full.Decisions) != 3 {
		t.Fatalf("decisions = %+v; want three answers", full.Decisions)
	}
	o.tokens["owner"] = o.cfg.AccessToken
	o.serverMode(t, func(context.Context, AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil })
	for _, who := range []string{"abir", "mia", "santosh"} {
		var want []factory.WorkstreamDecision
		for _, d := range full.Decisions {
			if d.From.Task == ordinary.ID || who == "santosh" || who == "abir" && d.From.Task == tasks[0].ID {
				want = append(want, d)
			}
		}
		t.Run(who+"/agent", func(t *testing.T) {
			d := &agentDoor{h: o.h, id: ws.ID, asker: who}
			project, err := d.Workstream(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			a, _ := json.Marshal(project.Decisions)
			b, _ := json.Marshal(nonNil(want))
			if string(a) != string(b) {
				t.Errorf("agent project decisions = %s; want %s", a, b)
			}
			line, err := d.Work(context.Background(), "ws_decisions", json.RawMessage(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			var got struct{ Decisions []struct{ ID, Text string } }
			if err := json.Unmarshal([]byte(line), &got); err != nil {
				t.Fatal(err)
			}
			var texts, expected []string
			for _, x := range got.Decisions {
				texts = append(texts, x.Text)
			}
			for _, x := range want {
				expected = append(expected, x.Text)
			}
			if !slices.Equal(texts, expected) {
				t.Errorf("agent decisions = %v; want %v", texts, expected)
			}
			packet, _ := o.h.taskPacket(context.Background(), d, ordinary.ID, "Write notes")
			modelText := packet.modelText()
			for _, x := range full.Decisions {
				visible := slices.Contains(expected, x.Text)
				if contains := strings.Contains(modelText, x.Text); contains != visible {
					t.Errorf("packet contains %q = %v; want %v", x.Text, contains, visible)
				}
			}
			taskList, err := d.tasks(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var gotJobs, wantJobs []string
			var wantIDs []int
			for _, task := range taskList {
				if _, job := factory.IsJobTask(task.ID); job {
					gotJobs = append(gotJobs, task.ID)
				}
			}
			for i, task := range tasks {
				if who == "santosh" || who == "abir" && i == 0 {
					wantJobs = append(wantJobs, task.ID)
					id, _ := factory.IsJobTask(task.ID)
					wantIDs = append(wantIDs, id)
				}
			}
			if !slices.Equal(gotJobs, wantJobs) || !slices.Equal(project.Jobs, wantIDs) {
				t.Errorf("agent tasks = %v, project jobs = %v; want %v, %v", gotJobs, project.Jobs, wantJobs, wantIDs)
			}
		})
		t.Run(who+"/retry", func(t *testing.T) {
			task := o.task(t, who, path, api.TaskCreate{Title: "Draft a summary", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
			o.do(t, who, "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]string{"state": "failed"}, 200, &task)
			var priced string
			o.h.config.TaskCommentEstimate = func(_ context.Context, _, _, words string) (float64, error) { priced = words; return .05, nil }
			o.do(t, who, "POST", path+"/tasks/"+task.ID+"/retry/estimate", task.Rev, api.TaskRetry{Model: "test/retry", CapUSD: .1, Scope: "project"}, 200, nil)
			for _, x := range full.Decisions {
				visible := slices.ContainsFunc(want, func(d factory.WorkstreamDecision) bool { return d.ID == x.ID })
				if strings.Contains(priced, x.Text) != visible {
					t.Errorf("retry packet contains %q = %v; want %v", x.Text, strings.Contains(priced, x.Text), visible)
				}
			}
		})
		for _, route := range []string{path, path + "/overview"} {
			t.Run(who+route, func(t *testing.T) {
				var got struct{ Decisions []factory.WorkstreamDecision }
				o.do(t, who, "GET", route, -1, nil, 200, &got)
				a, _ := json.Marshal(got.Decisions)
				b, _ := json.Marshal(nonNil(want))
				if string(a) != string(b) {
					t.Errorf("decisions = %s; want %s", a, b)
				}
			})
		}
		for _, d := range full.Decisions {
			t.Run(who+"/conflict/"+d.ID, func(t *testing.T) {
				task := o.task(t, who, path, api.TaskCreate{Title: "Draft a summary", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
				door := &agentDoor{h: o.h, id: ws.ID, asker: who}
				args, _ := json.Marshal(map[string]string{"task": task.ID, "decision": d.ID, "why": "Check the current direction"})
				_, err := door.Work(context.Background(), "ws_task_conflict", args)
				visible := slices.ContainsFunc(want, func(x factory.WorkstreamDecision) bool { return x.ID == d.ID })
				if visible && err != nil || !visible && (err == nil || !strings.Contains(err.Error(), "that decision is not one")) {
					t.Errorf("decision question readable = %v, error = %v", visible, err)
				}
			})
		}
		for _, d := range full.Decisions {
			t.Run(who+"/reference/"+d.ID, func(t *testing.T) {
				o.floor(t, who)
				var got api.Workstream
				o.do(t, who, "GET", "/v1/searchref/workstreams/"+ws.ID+"?ref="+d.ID, -1, nil, 200, &got)
				visible := slices.ContainsFunc(want, func(x factory.WorkstreamDecision) bool { return x.ID == d.ID })
				if visible && (len(got.Decisions) != 1 || got.Decisions[0].Text != d.Text) || !visible && len(got.Decisions) != 0 {
					t.Errorf("reference decisions = %+v; readable = %v", got.Decisions, visible)
				}
			})
		}
	}
}

func TestProjectActivityChecksEachRepositoryOncePerBatch(t *testing.T) {
	for _, answer := range []string{"readable", "unreadable", "unavailable"} {
		t.Run(answer, func(t *testing.T) {
			o, ws := repoProject(t)
			for range 100 {
				job, err := o.st.Create(factory.Item{Title: "Prepare release", Repo: "personal/tools", State: factory.StateNew, PolicyGroup: ws.ID})
				if err != nil {
					t.Fatal(err)
				}
				_, err = o.h.config.Record.Append(context.Background(), record.Event{Kind: record.WorkstreamChanged, Verb: "changed task", Object: "workstream:" + ws.ID, Handle: "santosh", Detail: factory.JobTaskID(job.ID)})
				if err != nil {
					t.Fatal(err)
				}
			}
			checks := 0
			o.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/repos/personal/tools" {
					t.Fatalf("unexpected lookup %s", r.URL)
				}
				checks++
				if answer == "unavailable" {
					return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
				}
				status := http.StatusNotFound
				if answer == "readable" {
					status = http.StatusOK
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
			})}
			for batch := range 2 {
				o.h.viewer.mu.Lock()
				clear(o.h.viewer.grants)
				o.h.viewer.mu.Unlock()
				var got struct{ Events []record.Event }
				o.do(t, "abir", "GET", "/v1/workstreams/"+ws.ID+"/activity", -1, nil, 200, &got)
				count := 0
				for _, e := range got.Events {
					if e.Verb == "changed task" {
						count++
					}
				}
				want := 0
				if answer == "readable" {
					want = 100
				}
				if count != want {
					t.Errorf("batch %d: events = %d; want %d", batch, count, want)
				}
				if checks != batch+1 {
					t.Errorf("batch %d: repository checks = %d; want %d", batch, checks, batch+1)
				}
			}
		})
	}
}

func TestProjectTaskInputsAndParentOnlyNameReadableJobs(t *testing.T) {
	o, ws, tasks := projectJobAsks(t)
	path := "/v1/workstreams/" + ws.ID
	inputs := []factory.TaskBriefInput{{Kind: factory.TaskInputTask, ID: tasks[0].ID, Why: "Release work"}, {Kind: factory.TaskInputTask, ID: tasks[1].ID, Why: "Release work"}}
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Write release notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}, Parent: tasks[1].ID, Brief: &factory.TaskBrief{Goal: "Describe the release", Deliverable: "Notes", Acceptance: []string{"Plain words", "Includes the changes"}, Inputs: inputs}})
	for _, who := range []string{"abir", "mia", "santosh"} {
		for _, route := range []string{path + "/tasks/" + task.ID, path + "/tasks", path + "/overview", "/v1/work"} {
			t.Run(who+route, func(t *testing.T) {
				var got api.WorkstreamTask
				if route == path+"/tasks/"+task.ID {
					o.do(t, who, "GET", route, -1, nil, 200, &got)
				} else {
					var list struct{ Tasks []api.WorkstreamTask }
					o.do(t, who, "GET", route, -1, nil, 200, &list)
					for _, x := range list.Tasks {
						if x.ID == task.ID {
							got = x
						}
					}
				}
				if got.ID != task.ID || got.Brief == nil {
					t.Fatalf("missing release notes task: %+v", got)
				}
				want := inputs
				parent := tasks[1].ID
				if who == "abir" {
					want = inputs[:1]
					parent = ""
				}
				if who == "mia" {
					want = nil
					parent = ""
				}
				if !slices.Equal(got.Brief.Inputs, want) || got.Parent != parent {
					t.Errorf("inputs = %+v, parent = %q; want %+v, %q", got.Brief.Inputs, got.Parent, want, parent)
				}
			})
		}
	}
}

func TestProjectRuleSuggestionOnlyCountsReadableDecisions(t *testing.T) {
	o, ws := repoProject(t)
	path := "/v1/workstreams/" + ws.ID
	job, err := o.st.Create(factory.Item{Title: "Prepare release", Repo: "personal/tools", State: factory.StateNew, PolicyGroup: ws.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, err = o.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		cur := all[ws.ID]
		cur.Steward = "abir"
		cur.Decisions = []factory.WorkstreamDecision{{ID: "dc_release", Text: "Use the release wording", State: factory.DecisionKept, By: "santosh", From: &factory.DecisionFrom{Kind: factory.DecisionFromAsk, Task: factory.JobTaskID(job.ID), AskKind: "docs wording", Recommended: true}}}
		all[ws.ID] = cur
		return []string{ws.ID}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = o.st.EditWorkstreamTasks(func(w store.TaskWrite) error {
		for i := range 11 {
			task := factory.WorkstreamTask{ID: fmt.Sprintf("tk_docs_%d", i), WS: ws.ID, Rev: 1, Title: "Write docs", State: factory.TaskNeeds, Owner: factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh"}, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}, Ask: &factory.TaskAsk{ID: fmt.Sprintf("ask_docs_%d", i), Title: "Keep this wording?", Kind: "docs wording", By: &factory.TaskEventBy{Kind: factory.TaskByAfi}}}
			if err := w.Put(task, 0); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, allRepos := range []bool{false, true} {
		t.Run(fmt.Sprint(allRepos), func(t *testing.T) {
			if allRepos {
				g := &scriptGitHub{t: t, allow: map[string]map[string]bool{"abir": {"personal/tools": true}}}
				o.h.config.GitHubHTTPClient = g.client()
				o.h.viewer.mu.Lock()
				clear(o.h.viewer.grants)
				o.h.viewer.mu.Unlock()
			}
			var got api.Workstream
			o.do(t, "abir", "GET", path, -1, nil, 200, &got)
			if got.RuleSuggestion == nil {
				t.Fatal("missing docs wording suggestion")
			}
			want := "11 Asks are waiting here, and 11 of them are about docs wording."
			if allRepos {
				want = "One of your last one answers about docs wording took Afi's recommendation unchanged. " + want
			}
			if got.RuleSuggestion.Why != want {
				t.Errorf("suggestion = %q; want %q", got.RuleSuggestion.Why, want)
			}
		})
	}
}

func TestProjectTaskThreadOnlyDescribesReadableJobs(t *testing.T) {
	o, ws, tasks := projectJobAsks(t)
	path := "/v1/workstreams/" + ws.ID
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Publish notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}, WaitingOn: []string{tasks[1].ID}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]any{"ask": factory.TaskAsk{Title: "Publish the notes?", Options: []factory.TaskAskOption{{ID: "yes", Label: "Publish"}}}}, 200, &task)
	o.now = o.now.Add(time.Second)
	o.do(t, "santosh", "PATCH", path+"/tasks/"+task.ID, task.Rev, map[string]any{"add_ask": map[string]any{"title": "Ready to publish?", "decider": map[string]string{"id": "abir"}}}, 200, &task)
	o.do(t, "santosh", "DELETE", path+"/tasks/"+tasks[1].ID, tasks[1].Rev, nil, 200, nil)
	for _, who := range []string{"abir", "mia", "santosh"} {
		t.Run(who, func(t *testing.T) {
			var got api.WorkstreamTaskEvents
			o.do(t, who, "GET", path+"/tasks/"+task.ID+"/events", -1, nil, 200, &got)
			if len(got.Events) == 0 {
				t.Fatal("missing dependency update")
			}
			want := "No longer waiting on other work."
			if who == "santosh" {
				want = "No longer waiting: “" + tasks[1].Title + "” was deleted"
			}
			if got.Events[len(got.Events)-1].Text != want {
				t.Errorf("dependency update = %q; want %q", got.Events[len(got.Events)-1].Text, want)
			}
		})
	}
	if _, err := o.st.SetOrgKey(modelsource.DefaultID, "fixture", "santosh", ""); err != nil {
		t.Fatal(err)
	}
	o.h.config.AfiBriefModel = func() string { return "deepseek/deepseek-v4.1-flash" }
	o.h.config.AfiBriefPrice = func(context.Context, string, string) (factory.AfiPrice, error) {
		return factory.AfiPrice{Prompt: .1, Completion: .2}, nil
	}
	for _, who := range []string{"abir", "santosh"} {
		t.Run(who+"/context", func(t *testing.T) {
			settings := map[string]any{"space": "org", "timezone": "UTC", "daily_cap_usd": .1, "morning": "08:00", "notes_per_day": 1}
			var quote factory.AfiBriefQuote
			o.do(t, who, "POST", "/v1/afi/brief/quote", 0, settings, 200, &quote)
			settings["quote_id"] = quote.ID
			o.do(t, who, "PUT", "/v1/afi/brief/configure", 0, settings, 200, nil)
			var prompt string
			o.h.config.AfiAskContextRun = func(_ context.Context, _, selected, words string, _ factory.AfiPrice) (string, string, float64, error) {
				prompt = words
				options := task.Ask.Options
				if who == "abir" {
					options = task.Asks[0].Options
				}
				var outcomes []factory.AfiAskOutcome
				for _, option := range options {
					outcomes = append(outcomes, factory.AfiAskOutcome{Answer: option.Label, Effects: []string{"Records the answer."}})
				}
				reply, _ := json.Marshal(map[string]any{"happened": []string{"The dependency was deleted.", "The notes need a decision."}, "why": "The notes need a decision.", "outcomes": outcomes})
				return string(reply), selected, .0001, nil
			}
			ask := task.Ask.ID
			if who == "abir" {
				ask = task.Asks[0].ID
			}
			id := "task:" + ws.ID + ":" + task.ID + ":" + ask
			o.do(t, who, "GET", "/v1/afi/asks/"+id+"/context", -1, nil, 200, nil)
			if strings.Contains(prompt, tasks[1].Title) != (who == "santosh") {
				t.Errorf("Ask context contains job title = %v; want %v", strings.Contains(prompt, tasks[1].Title), who == "santosh")
			}
		})
	}
}

func TestProjectFileTaskLinksOnlyNameReadableJobs(t *testing.T) {
	o, ws, tasks := projectJobAsks(t)
	path := "/v1/workstreams/" + ws.ID
	used := []string{tasks[0].ID, tasks[1].ID}
	var file api.WorkstreamFile
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: factory.FileDocument, Name: "Release notes", BodyMD: "Shared release notes", FromTask: tasks[1].ID}, 201, &file)
	for _, who := range []string{"abir", "mia", "santosh"} {
		t.Run(who, func(t *testing.T) {
			var changed api.WorkstreamFile
			o.do(t, who, "PATCH", path+"/files/"+file.ID, file.Rev, api.FilePatch{UsedBy: &used, Edited: "person"}, 200, &changed)
			file.Rev = changed.Rev
			want := used
			from := tasks[1].ID
			if who == "abir" {
				want = used[:1]
				from = ""
			}
			if who == "mia" {
				want = nil
				from = ""
			}
			check := func(got api.WorkstreamFile) {
				t.Helper()
				if got.ID != file.ID || got.FromTask != from || !slices.Equal(got.UsedBy, want) {
					t.Errorf("file task links = %q, %v; want %q, %v", got.FromTask, got.UsedBy, from, want)
				}
			}
			check(changed)
			for _, route := range []string{path + "/files", path + "/overview", "/v1/searchref/workstreams/" + ws.ID + "/files?ref=" + file.ID} {
				o.floor(t, who)
				var out struct{ Files []api.WorkstreamFile }
				o.do(t, who, "GET", route, -1, nil, 200, &out)
				found := false
				for _, f := range out.Files {
					if f.ID == file.ID {
						found = true
						check(f)
					}
				}
				if !found {
					t.Errorf("%s did not include the shared file", route)
				}
			}
			found := false
			for _, block := range strings.Split(projectViewerReplay(t, o.h, o.tokens[who]), "\n\n") {
				if !strings.Contains(block, "event: "+api.EventWorkstreamChanged+"\n") {
					continue
				}
				_, data, ok := strings.Cut(block, "\ndata: ")
				if !ok {
					continue
				}
				var event api.WorkstreamEvent
				if err := json.Unmarshal([]byte(data), &event); err != nil {
					t.Fatal(err)
				}
				if event.PartID == file.ID && len(event.Flagged) > 0 {
					found = true
					if !slices.Equal(event.Flagged, want) {
						t.Errorf("file update flags = %v; want %v", event.Flagged, want)
					}
				}
			}
			if who != "mia" && !found {
				t.Error("missing file update flags")
			}
		})
	}
}
