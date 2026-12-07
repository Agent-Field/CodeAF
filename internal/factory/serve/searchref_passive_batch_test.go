package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// Preserve the per-project read path as the oracle for ordering and limits.
func (h *Handler) searchRefWorkPerProject(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	if len(query) > 257 {
		h.fail(w, http.StatusUnprocessableEntity, "work search is limited to 257 bytes")
		return
	}
	people := make(map[string]bool)
	if handles := r.URL.Query()["person"]; len(handles) > 100 {
		h.fail(w, http.StatusUnprocessableEntity, "related work is limited to 100 people")
		return
	} else {
		for _, handle := range handles {
			if handle = factory.NormalizeHandle(handle); handle != "" {
				people[handle] = true
			}
		}
	}
	askedBy := factory.NormalizeHandle(r.URL.Query().Get("asked_by"))
	asksPerTask := 32
	if askedBy != "" {
		// The dedicated Ask summary can show up to 50 eligible rows.
		asksPerTask = 50
	}
	v, err := h.wsViewer(r)
	if h.failed(w, err) {
		return
	}
	work, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	jobs, err := h.searchRefJobs(r)
	if h.failed(w, err) || h.authFailed(w, r) {
		return
	}
	out := api.WorkHome{Workstreams: []api.WorkHomeRow{}, Tasks: []factory.WorkstreamTask{}, People: []api.WorkstreamMember{}}
	projects := make([]factory.OrgWorkstream, 0, len(work))
	scope := r.URL.Query().Get("workstream")
	for _, ws := range work {
		if (scope == "" || ws.ID == scope) && ws.ArchivedAt == nil && inWorkstream(v, ws) {
			projects = append(projects, ws)
		}
	}
	slices.SortFunc(projects, func(a, b factory.OrgWorkstream) int { return strings.Compare(a.ID, b.ID) })
	const projectsMost, tasksMost = 100, 500
	var projectHits [3][]api.WorkHomeRow
	var taskHits [3][]factory.WorkstreamTask
	nameOf := h.personNames()
	for _, ws := range projects {
		if r.Context().Err() != nil {
			return
		}
		if rank := searchRefRank(ws.Name, query); askedBy == "" && rank < len(projectHits) {
			row := api.WorkHomeRow{WorkstreamSummary: api.WorkstreamSummary{ID: ws.ID, Name: ws.Name, Stage: ws.Stage}}
			if query == "" {
				row.People = h.workstreamPeople(ws, nameOf)
			}
			if len(people) == 0 || slices.ContainsFunc(row.People, func(member api.WorkstreamMember) bool {
				return member.Kind == api.MemberPerson && people[factory.NormalizeHandle(member.ID)] ||
					slices.ContainsFunc(member.Members, func(id string) bool { return people[id] })
			}) {
				if len(projectHits[rank]) == projectsMost {
					out.Truncated = true
				} else {
					projectHits[rank] = append(projectHits[rank], row)
				}
			}
		}

		tasks, err := h.searchRefTasks(ws, jobs[ws.ID])
		if h.failed(w, err) {
			return
		}
		for _, task := range tasks {
			rank := searchRefRank(task.Title, query)
			if rank >= len(taskHits) {
				continue
			}
			slim := factory.WorkstreamTask{ID: task.ID, WS: task.WS, Title: task.Title, State: task.State}
			if query == "" {
				slim.Owner, slim.DoneBy = task.Owner, task.DoneBy
				if task.State == factory.TaskNeeds {
					for _, ask := range factory.OpenAsks(task) {
						if askedBy != "" || len(people) != 0 {
							if ask.ID == "" || ask.By == nil || ask.By.Kind != factory.TaskByPerson ||
								factory.NormalizeHandle(factory.AskDecider(task, ask).ID) != factory.NormalizeHandle(v.Handle) {
								continue
							}
							author := factory.NormalizeHandle(ask.By.ID)
							if askedBy != "" && askedBy != author || askedBy == "" && !people[author] {
								continue
							}
						}
						if len(slim.Asks) == asksPerTask {
							out.Truncated = true
							break
						}
						a := factory.TaskAsk{ID: ask.ID, Title: ask.Title, By: ask.By, Decider: ask.Decider, AskedAt: ask.AskedAt}
						slim.Asks = append(slim.Asks, a)
					}
				}
				if len(slim.Asks) == 0 && (askedBy != "" || len(people) != 0 &&
					!(task.Owner.Kind == factory.TaskOwnerPerson && people[factory.NormalizeHandle(task.Owner.ID)]) &&
					!(task.DoneBy.Kind == factory.TaskByPerson && people[factory.NormalizeHandle(task.DoneBy.ID)])) {
					continue
				}
			}
			if len(taskHits[rank]) == tasksMost {
				out.Truncated = true
				continue
			}
			taskHits[rank] = append(taskHits[rank], slim)
		}
	}
	for rank := range taskHits {
		out.Tasks = append(out.Tasks, taskHits[rank]...)
		out.Workstreams = append(out.Workstreams, projectHits[rank]...)
	}
	var tasksTruncated, projectsTruncated bool
	out.Tasks, tasksTruncated = searchRefRows(out.Tasks, tasksMost, searchRefBudget*3/4)
	out.Workstreams, projectsTruncated = searchRefRows(out.Workstreams, projectsMost, searchRefBudget/4)
	out.Truncated = out.Truncated || tasksTruncated || projectsTruncated
	h.searchRefWrite(w, out)
}

func TestSearchReferenceWorkBatchesTasksAndDeletions(t *testing.T) {
	for _, size := range []int{3, 30} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			o := newWSOrg(t)
			ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"}).ID
			for i := 1; i < size; i++ {
				o.create(t, "santosh", api.WorkstreamNew{Name: fmt.Sprintf("Project %d", i)})
			}
			private := o.create(t, "mia", api.WorkstreamNew{Name: "Other person's project"}).ID
			archived := o.create(t, "santosh", api.WorkstreamNew{Name: "Archived project"}).ID
			if _, err := o.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
				p := all[archived]
				p.ArchivedAt = &o.now
				all[archived] = p
				return []string{archived}, nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := o.st.SetRepos([]string{"acme/api"}); err != nil {
				t.Fatal(err)
			}
			visibleJob := addGlanceJob(t, o, ws, "acme/api", "Fresh release scan")
			hiddenJob := addGlanceJob(t, o, ws, "acme/api", "Hidden release scan")
			jobID := func(n int) string { return fmt.Sprintf("%s%d", factory.TaskJobPrefix, n) }
			if err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error {
				for i := range 512 {
					task := factory.WorkstreamTask{ID: fmt.Sprintf("t%03d", i), WS: ws, Title: "Launch details", State: factory.TaskNeeds,
						Owner: factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh"}}
					task.Ask = &factory.TaskAsk{ID: "other", By: &factory.TaskEventBy{Kind: factory.TaskByPerson, ID: "mia"}, Decider: &factory.PersonRef{ID: "abir"}}
					switch i {
					case 0:
						task.Title = "Unrelated"
					case 510:
						task.Owner.ID, task.Ask = "mia", nil
					case 511:
						task.Title, task.Ask.ID, task.Ask.Decider = "Launch", "mine", nil
					}
					if err := w.Put(task, 0); err != nil {
						return err
					}
				}
				for _, id := range []string{private, archived} {
					task := factory.WorkstreamTask{ID: id + "-task", WS: id, Title: "Launch", State: factory.TaskUpNext}
					if err := w.Put(task, 0); err != nil {
						return err
					}
				}
				return w.Hide(ws, jobID(hiddenJob), store.TaskDeletion{})
			}); err != nil {
				t.Fatal(err)
			}

			for _, tc := range []struct {
				query     string
				tasks     int
				truncated bool
			}{
				{"query=launch", 500, true},
				{"person=mia", 2, false},
				{"asked_by=mia", 1, false},
				{"query=release+scan", 1, false},
			} {
				t.Run(tc.query, func(t *testing.T) {
					url := "/v1/searchref/work?" + tc.query
					r := o.h.bindPassiveRead(authRequest(httptest.NewRequest("GET", url, nil)))
					r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
					want := httptest.NewRecorder()
					oldReads := countStoreReads(func() {
						o.h.searchRefWorkPerProject(want, r)
					}, "WorkstreamTasks", "HiddenTaskIDs")
					if oldReads["WorkstreamTasks"] != size || oldReads["HiddenTaskIDs"] != size {
						t.Fatalf("per-project reads = %v, want %d each", oldReads, size)
					}

					var got *httptest.ResponseRecorder
					reads := countStoreReads(func() {
						got = identityRequest(o.h, "GET", url, "", o.tokens["santosh"], nil)
					}, "WorkstreamTasks", "HiddenTaskIDs", "WorkstreamTasksOf", "HiddenTaskIDsOf")
					if got.Code != http.StatusOK || got.Code != want.Code || got.Body.String() != want.Body.String() {
						t.Fatalf("response differs from the per-project oracle (status %d vs %d, body lengths %d vs %d)", got.Code, want.Code, got.Body.Len(), want.Body.Len())
					}
					expect := map[string]int{"WorkstreamTasks": 0, "HiddenTaskIDs": 0, "WorkstreamTasksOf": 1, "HiddenTaskIDsOf": 1}
					if !reflect.DeepEqual(reads, expect) {
						t.Fatalf("project reads = %v, want %v", reads, expect)
					}
					var reply api.WorkHome
					if err := json.Unmarshal(got.Body.Bytes(), &reply); err != nil {
						t.Fatal(err)
					}
					if len(reply.Tasks) != tc.tasks || reply.Truncated != tc.truncated {
						t.Fatalf("%s: %d tasks, truncated=%v", tc.query, len(reply.Tasks), reply.Truncated)
					}
					switch tc.query {
					case "query=launch":
						if reply.Tasks[0].ID != "t511" {
							t.Fatalf("exact match = %+v", reply.Tasks[0])
						}
					case "query=release+scan":
						if reply.Tasks[0].ID != jobID(visibleJob) {
							t.Fatalf("visible derived job = %+v", reply.Tasks[0])
						}
					default:
						if last := reply.Tasks[len(reply.Tasks)-1]; last.ID != "t511" || len(last.Asks) != 1 || last.Asks[0].ID != "mine" {
							t.Fatalf("eligible ask = %+v", last)
						}
					}
				})
			}
		})
	}
}

func TestSearchReferenceWorkCancelsBetweenBatchReads(t *testing.T) {
	o := newWSOrg(t)
	for _, name := range []string{"First", "Second"} {
		o.create(t, "santosh", api.WorkstreamNew{Name: name})
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequest("GET", "/v1/searchref/work", nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
	var reads int
	stop := store.Observe(func(op string) {
		switch op {
		case "WorkstreamTasksOf":
			reads++
			cancel()
		case "HiddenTaskIDsOf":
			t.Error("search began another batch after cancellation")
		}
	})
	defer stop()
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	if reads != 1 || w.Body.Len() != 0 {
		t.Fatalf("canceled search made %d task batches and wrote %q", reads, w.Body)
	}
}
