package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestProjectTaskDependencyUpdatesOnlyDescribeReadableJobs(t *testing.T) {
	o, ws, jobs := projectJobAsks(t)
	path := "/v1/workstreams/" + ws.ID
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Publish notes", Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"}, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}, WaitingOn: []string{jobs[1].ID}})
	taskURL := path + "/tasks/" + task.ID
	for _, who := range []string{"abir", "santosh"} {
		o.do(t, who, "PUT", path+"/follows/task/"+task.ID, task.Rev, map[string]bool{"on": true}, 200, nil)
	}
	for _, phase := range []string{"deleted", "restored", "unlinked"} {
		o.now = o.now.Add(time.Second)
		switch phase {
		case "deleted":
			o.do(t, "santosh", "DELETE", path+"/tasks/"+jobs[1].ID, jobs[1].Rev, nil, 200, nil)
		case "restored":
			o.do(t, "santosh", "POST", path+"/tasks/"+jobs[1].ID+"/restore", -1, nil, 200, nil)
		case "unlinked":
			o.do(t, "santosh", "GET", taskURL, -1, nil, 200, &task)
			o.do(t, "abir", "PATCH", taskURL, task.Rev, map[string]any{"waiting_on": []string{}}, 200, &task)
		}
		var full api.WorkstreamTaskEvents
		o.do(t, "santosh", "GET", taskURL+"/events", -1, nil, 200, &full)
		if len(full.Events) == 0 || !strings.Contains(full.Events[len(full.Events)-1].Text, jobs[1].Title) {
			t.Fatalf("%s: the repository reader lost the dependency history: %+v", phase, full.Events)
		}
		for _, who := range []string{"santosh", "abir"} {
			t.Run(phase+"/"+who, func(t *testing.T) {
				var thread api.WorkstreamTaskEvents
				o.do(t, who, "GET", taskURL+"/events", -1, nil, 200, &thread)
				var follows api.FollowChanges
				o.do(t, who, "GET", path+"/follows/task/"+task.ID+"/changes", -1, nil, 200, &follows)
				if len(thread.Events) != len(full.Events) || len(follows.Changes) == 0 {
					t.Fatalf("missing task updates: thread %+v, follows %+v", thread, follows)
				}
				groups := [][]factory.WorkstreamTaskEvent{thread.Events, follows.Changes}
				var detail api.WorkstreamTask
				o.do(t, who, "GET", taskURL, -1, nil, 200, &detail)
				if detail.FollowUpdates != nil {
					groups = append(groups, []factory.WorkstreamTaskEvent{detail.FollowUpdates.Last})
				}
				if phase == "unlinked" {
					actions := []string{"inspect"}
					if who == "abir" {
						actions = append(actions, "release", "release")
					}
					for _, action := range actions {
						var moved struct{ Payload *store.TaskTransferPayload }
						o.do(t, who, "POST", taskURL+"/place-transfer", -1, store.TaskPlaceTransfer{Token: "move-notes-" + who, Rev: task.Rev, Person: who, Action: action}, 200, &moved)
						if moved.Payload == nil || len(moved.Payload.Events) != len(full.Events) {
							t.Fatalf("missing transfer history: %+v", moved)
						}
						groups = append(groups, moved.Payload.Events)
					}
				}
				for _, events := range groups {
					for _, event := range events {
						if who == "abir" && (strings.Contains(event.Text, jobs[1].Title) || strings.Contains(event.Text, jobs[1].ID)) {
							t.Errorf("a member without repository access received %q", event.Text)
						}
						if who == "santosh" {
							for _, original := range full.Events {
								if original.ID == event.ID && !reflect.DeepEqual(event, original) {
									t.Errorf("the repository reader's update changed: got %+v; want %+v", event, original)
								}
							}
						}
					}
				}
			})
		}
	}
}

func TestProjectTaskConflictOnlyDescribesReadableDecisions(t *testing.T) {
	for _, ownAsk := range []bool{false, true} {
		t.Run(map[bool]string{false: "additional ask", true: "own ask"}[ownAsk], func(t *testing.T) {
			o, ws, jobs := projectJobAsks(t)
			path := "/v1/workstreams/" + ws.ID
			original := o.h.config.GitHubHTTPClient
			o.h.config.GitHubHTTPClient = (&scriptGitHub{t: t, allow: map[string]map[string]bool{"abir": {"acme/api": true, "personal/tools": true}}}).client()
			o.h.viewer.mu.Lock()
			clear(o.h.viewer.grants)
			o.h.viewer.mu.Unlock()
			for _, job := range jobs {
				o.do(t, "abir", "POST", path+"/tasks/"+job.ID+"/answer", -1, api.TaskAnswer{Ask: job.Asks[0].ID, Option: "yes"}, 200, nil)
			}
			o.h.config.GitHubHTTPClient = original
			o.h.viewer.mu.Lock()
			clear(o.h.viewer.grants)
			o.h.viewer.mu.Unlock()
			var project api.Workstream
			o.do(t, "santosh", "GET", path, -1, nil, 200, &project)
			for _, decision := range project.Decisions {
				task := o.task(t, "santosh", path, api.TaskCreate{Title: "Write release notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
				taskURL := path + "/tasks/" + task.ID
				door := &agentDoor{h: o.h, id: ws.ID, asker: "santosh"}
				args, _ := json.Marshal(map[string]string{"task": task.ID, "decision": decision.ID, "why": "Confirm the current direction"})
				if _, err := door.Work(context.Background(), "ws_task_conflict", args); err != nil {
					t.Fatal(err)
				}
				o.do(t, "santosh", "GET", taskURL, -1, nil, 200, &task)
				if len(task.Asks) != 1 || !strings.Contains(task.Asks[0].Detail, decision.Text) {
					t.Fatalf("missing conflict context: %+v", task)
				}
				if ownAsk {
					// Older tasks can keep their question in the task's own Ask.
					err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error {
						task.Ask, task.Asks = &task.Asks[0], nil
						return w.Put(task, task.Rev)
					})
					if err != nil {
						t.Fatal(err)
					}
				}
				for _, who := range []string{"abir", "santosh"} {
					// Reporting a failure raises an owner question. It must not
					// replace a conflict, even one this agent cannot read.
					if ownAsk {
						agent := &agentDoor{h: o.h, id: ws.ID, asker: who}
						update := json.RawMessage(`{"task":"` + task.ID + `","state":"failed"}`)
						if _, err := agent.Work(t.Context(), "ws_task_update", update); err == nil || !strings.Contains(err.Error(), "decision") {
							t.Fatalf("agent replacing a pending decision: %v", err)
						}
					}
					readable := who == "santosh" || decision.From.Task == jobs[0].ID
					ask := task.Ask
					if ask == nil {
						ask = &task.Asks[0]
					}
					refURL := "/v1/searchref/workstreams/" + ws.ID + "/tasks/" + task.ID + "?ask=" + ask.ID
					for _, route := range []string{taskURL, path + "/tasks", path + "/overview", refURL} {
						var got api.WorkstreamTask
						if route == taskURL || route == refURL {
							o.do(t, who, "GET", route, -1, nil, 200, &got)
						} else {
							var list api.WorkstreamTasks
							o.do(t, who, "GET", route, -1, nil, 200, &list)
							for _, row := range list.Tasks {
								if row.ID == task.ID {
									got = row
								}
							}
						}
						if got.ID != task.ID || got.State != factory.TaskNeeds {
							t.Fatalf("missing paused task: %+v", got)
						}
						data, _ := json.Marshal(got)
						if strings.Contains(string(data), decision.Text) != readable {
							t.Errorf("%s %s contains decision words = %v; want %v: %s", who, route, strings.Contains(string(data), decision.Text), readable, data)
						}
						if readable && route != refURL && (!reflect.DeepEqual(got.Ask, task.Ask) || !reflect.DeepEqual(got.Asks, task.Asks)) {
							t.Errorf("%s lost readable conflict context: %+v", who, got)
						}
					}
					var thread api.WorkstreamTaskEvents
					o.do(t, who, "GET", taskURL+"/events", -1, nil, 200, &thread)
					if len(thread.Events) == 0 || who == "santosh" && !strings.Contains(thread.Events[len(thread.Events)-1].Text, decision.Text) {
						t.Errorf("missing conflict update for %s: %+v", who, thread.Events)
					}
					for _, event := range thread.Events {
						if who == "abir" && decision.From.Task == jobs[1].ID && strings.Contains(event.Text, decision.Text) {
							t.Errorf("a member without repository access received %q", event.Text)
						}
					}
				}
			}
		})
	}
}

func TestBotCanAskAnotherMemberWhileTheOwnerDecidesAConflict(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var ws api.Workstream
	o.do(t, "owner", "GET", path, -1, nil, 200, &ws)
	owner, other := ws.Owner.ID, ws.Shares[0].ID
	o.do(t, owner, "PATCH", path, ws.Rev, api.WorkstreamPatch{Decisions: &[]api.WorkstreamDecision{{Text: "Keep the current price", State: factory.DecisionKept}}}, 200, &ws)
	bot := o.contractBot(t, owner, "Launch helper", "")

	for _, field := range []string{"ask", "add_ask"} {
		t.Run(field, func(t *testing.T) {
			task := o.task(t, owner, path, api.TaskCreate{Title: "Announce a price change", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
			taskURL := path + "/tasks/" + task.ID
			// The decision check raises the conflict (ws_task_conflict): a
			// person's own Ask cannot carry one (factory.ApplyPatch).
			raiseConflict(t, o, ws.ID, owner, task.ID, ws.Decisions[0].ID)
			o.do(t, owner, "GET", taskURL, -1, nil, 200, &task)
			// Older tasks keep the decision in the owner's question slot.
			err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error {
				ask := task.Asks[0]
				ask.Decider = nil
				task.Ask, task.Asks = &ask, nil
				return w.Put(task, task.Rev)
			})
			if err != nil {
				t.Fatal(err)
			}
			var paused, updated api.WorkstreamTask
			o.do(t, owner, "GET", taskURL, -1, nil, 200, &paused)
			if paused.Ask == nil || paused.Ask.Against == nil || paused.State != factory.TaskNeeds {
				t.Fatal("expected the owner to have a pending decision")
			}
			for _, replace := range []any{
				nil,
				factory.TaskAsk{Title: "Confirm date?", Decider: &factory.PersonRef{ID: owner}},
				factory.TaskAsk{ID: paused.Ask.ID, Title: "Confirm date?", Decider: &factory.PersonRef{ID: other}},
			} {
				w := o.botDo(t, bot.Token, "PATCH", taskURL, paused.Rev, map[string]any{"ask": replace}, 403, nil)
				assertBotRefusal(t, w, "pending decision")
			}

			question := factory.TaskAsk{Title: "Confirm date?", Decider: &factory.PersonRef{ID: other}}
			o.botDo(t, bot.Token, "PATCH", taskURL, paused.Rev, map[string]any{field: question}, 200, &updated)
			if updated.State != factory.TaskNeeds || !reflect.DeepEqual(updated.Ask, paused.Ask) {
				t.Fatalf("the bot changed the pause: %s, %+v", updated.State, updated.Ask)
			}
			if len(updated.Asks) != 1 || updated.Asks[0].Title != question.Title || updated.Asks[0].Decider == nil || updated.Asks[0].Decider.ID != other {
				t.Fatalf("expected a separate question for the other member, got %+v", updated.Asks)
			}
		})
	}
}

// raiseConflict pauses task on decision as the decision check does, through
// the agent door's ws_task_conflict, acting for asker.
func raiseConflict(t *testing.T, o *wsOrg, ws, asker, task, decision string) {
	t.Helper()
	door := &agentDoor{h: o.h, id: ws, asker: asker}
	args, _ := json.Marshal(map[string]string{"task": task, "decision": decision, "why": "The price would change."})
	if _, err := door.Work(context.Background(), "ws_task_conflict", args); err != nil {
		t.Fatal(err)
	}
}

func TestBotCannotShadowAnotherMembersPendingDecision(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var ws api.Workstream
	o.do(t, "owner", "GET", path, -1, nil, 200, &ws)
	owner, other := ws.Owner.ID, ws.Shares[0].ID
	o.do(t, other, "PATCH", path, ws.Rev, api.WorkstreamPatch{Decisions: &[]api.WorkstreamDecision{{Text: "Keep the current price", State: factory.DecisionKept}}}, 200, &ws)
	bot := o.contractBot(t, owner, "Launch helper", "")

	task := o.task(t, owner, path, api.TaskCreate{Title: "Announce a price change", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	taskURL := path + "/tasks/" + task.ID
	// The decision is another member's, so its question sits among Asks.
	raiseConflict(t, o, ws.ID, owner, task.ID, ws.Decisions[0].ID)
	var paused api.WorkstreamTask
	o.do(t, owner, "GET", taskURL, -1, nil, 200, &paused)
	if paused.State != factory.TaskNeeds || len(paused.Asks) != 1 || paused.Asks[0].Against == nil {
		t.Fatalf("expected %s's decision among Asks, got %s %+v", other, paused.State, paused.Asks)
	}
	// An owner's question with the conflict's id would be answered in its place.
	shadow := factory.TaskAsk{ID: paused.Asks[0].ID, Title: "Confirm date?"}
	w := o.botDo(t, bot.Token, "PATCH", taskURL, paused.Rev, map[string]any{"ask": shadow}, 403, nil)
	assertBotRefusal(t, w, "pending decision")

	var updated api.WorkstreamTask
	o.botDo(t, bot.Token, "PATCH", taskURL, paused.Rev, map[string]any{"ask": factory.TaskAsk{Title: "Confirm date?"}}, 200, &updated)
	if updated.State != factory.TaskNeeds || len(updated.Asks) != 1 || updated.Asks[0].ID != paused.Asks[0].ID {
		t.Fatalf("a separate owner question changed the pause: %s %+v", updated.State, updated.Asks)
	}
}

func TestProjectTaskViewPreservesCrewDoerShape(t *testing.T) {
	for _, mode := range []string{api.FactoryTeam, api.FactorySolo} {
		t.Run(mode, func(t *testing.T) {
			o, path := taskOrg(t, "edit")
			o.h.config.Mode = mode
			o.h.config.WorkstreamAgents = func(factory.OrgWorkstream) []WorkstreamAgent {
				return []WorkstreamAgent{{ID: "ag-copy", Name: "Copy crew", Crew: true}}
			}
			task := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByCrew, CrewID: "ag-copy"}})
			taskURL := path + "/tasks/" + task.ID
			o.do(t, "santosh", "PATCH", taskURL, task.Rev, map[string]any{"add_ask": map[string]any{"title": "Publish?", "decider": map[string]string{"id": "abir"}}}, 200, &task)
			r := httptest.NewRequest(http.MethodPost, taskURL+"/view", strings.NewReader(`{"ask":"`+task.Asks[0].ID+`","text":"Ready to publish"}`))
			r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
			r.Header.Set("User-Agent", "codeaf-app")
			w := httptest.NewRecorder()
			o.h.ServeHTTP(w, r)
			var got api.WorkstreamTask
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
				t.Fatalf("add view: %d %s", w.Code, w.Body)
			}
			want := `{"kind":"crew","name":"Copy crew","crew_id":"ag-copy"}`
			doer, _ := json.Marshal(got.DoneBy)
			if string(doer) != want || len(got.Asks[0].Views) != 1 {
				t.Errorf("view response: done_by = %s; want %s, task = %+v", doer, want, got)
			}
		})
	}
}
