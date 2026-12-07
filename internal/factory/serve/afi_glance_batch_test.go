package serve

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func countStoreReads(run func(), ops ...string) map[string]int {
	counts := make(map[string]int, len(ops))
	for _, op := range ops {
		counts[op] = 0
	}
	var mu sync.Mutex
	stop := store.Observe(func(op string) {
		mu.Lock()
		defer mu.Unlock()
		if _, count := counts[op]; count {
			counts[op]++
		}
	})
	defer stop()
	run()
	stop()
	mu.Lock()
	defer mu.Unlock()
	out := make(map[string]int, len(counts))
	for op, count := range counts {
		out[op] = count
	}
	return out
}

func TestAfiGlanceReadsTheJobFloorOnce(t *testing.T) {
	o := newWSOrg(t)
	const projects = 12
	var first string
	for i := range projects {
		ws := o.create(t, "santosh", api.WorkstreamNew{Name: fmt.Sprintf("Project %d", i)}).ID
		if i == 0 {
			first = ws
		}
		// Keep one visible project with an empty floor slice.
		if i < projects-1 {
			addGlanceJob(t, o, ws, "acme/api", fmt.Sprintf("Visible %d", i))
		}
	}
	archived := o.create(t, "santosh", api.WorkstreamNew{Name: "Archived project"}).ID
	addGlanceJob(t, o, archived, "acme/archived", "Archived task")
	if _, err := o.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		ws := all[archived]
		ws.ArchivedAt = &o.now
		all[archived] = ws
		return []string{archived}, nil
	}); err != nil {
		t.Fatal(err)
	}
	hidden := addGlanceJob(t, o, first, "acme/api", "Hidden job")
	if err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error {
		return w.Hide(first, fmt.Sprintf("%s%d", factory.TaskJobPrefix, hidden), store.TaskDeletion{})
	}); err != nil {
		t.Fatal(err)
	}
	addGlanceJob(t, o, first, "acme/denied", "Denied job")
	client := o.h.config.GitHubHTTPClient
	o.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/repos/acme/archived":
			t.Error("glance checked a repository belonging only to an archived project")
		case "/repos/acme/denied":
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return client.Do(r)
	})}
	for _, who := range []string{"santosh", "mia"} {
		t.Run(who, func(t *testing.T) {
			path := "/v1/afi/glance?timezone=UTC"
			oracleRequest := authRequest(httptest.NewRequest("GET", path, nil))
			oracleRequest.Header.Set("Authorization", "Bearer "+o.tokens[who])
			oracleWriter := httptest.NewRecorder()
			var want api.AfiGlance
			before := countStoreReads(func() {
				want = glanceWithPerProjectReads(t, o, oracleWriter, oracleRequest)
			}, "List", "JobWorkstreams")
			visible, jobs := projects, projects-1
			if who == "mia" {
				visible, jobs = 0, 0
			}
			if want.Counts.UpNext != jobs {
				t.Fatalf("oracle counted %d jobs, want %d", want.Counts.UpNext, jobs)
			}
			if expected := map[string]int{"List": visible, "JobWorkstreams": 2 * visible}; !reflect.DeepEqual(before, expected) {
				t.Fatalf("per-project reads = %v, want %v", before, expected)
			}
			o.h.write(oracleWriter, http.StatusOK, want)

			var status int
			var body string
			after := countStoreReads(func() {
				got := identityRequest(o.h, "GET", path, "", o.tokens[who], nil)
				status, body = got.Code, got.Body.String()
			}, "List", "JobWorkstreams")
			if status != http.StatusOK || body != oracleWriter.Body.String() {
				t.Fatalf("response = %d %s, want %s", status, body, oracleWriter.Body)
			}
			batches := 0
			if visible > 0 {
				batches = 1
			}
			if expected := map[string]int{"List": batches, "JobWorkstreams": batches}; !reflect.DeepEqual(after, expected) {
				t.Fatalf("glance reads = %v, want %v", after, expected)
			}
		})
	}
}

func addGlanceJob(t *testing.T, o *wsOrg, ws, repo, title string) int {
	t.Helper()
	job, err := o.st.Create(factory.Item{Title: title, Repo: repo, PolicyGroup: ws, Kind: factory.KindIssue, State: factory.StateQueued})
	if err != nil {
		t.Fatal(err)
	}
	return job.ID
}

func glanceWithPerProjectReads(t *testing.T, o *wsOrg, w http.ResponseWriter, r *http.Request) api.AfiGlance {
	t.Helper()
	h := o.h
	v, ok := h.afiViewer(w, r)
	if !ok {
		t.Fatal("fixture could not authenticate")
	}
	workstreams, err := o.st.Workstreams()
	if err != nil {
		t.Fatal(err)
	}
	var tasks []factory.WorkstreamTask
	orders := map[orderKey]string{}
	for _, ws := range workstreams {
		if ws.ArchivedAt != nil || !inWorkstream(v, ws) || !v.canSee(ws) {
			continue
		}
		got, err := h.readTasks(r, ws)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, got...)
		kept, err := o.st.WorkstreamOrders(ws.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, order := range kept {
			orders[orderKey{ws.ID, order.ID}] = order.Title
		}
	}
	out := afiGlanceOf(v.Handle, h.clock(), time.UTC, tasks, orders)
	if err := h.afiForecastsPerTask(&out, tasks); err != nil {
		t.Fatal(err)
	}
	out.You.Name = h.afiPersonName(v.Handle)
	return out
}

func TestAfiGlanceKeepsRepositoryDenialAfterSignInEnds(t *testing.T) {
	for _, oracle := range []bool{true, false} {
		t.Run(fmt.Sprint(oracle), func(t *testing.T) {
			o := newWSOrg(t)
			ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Project"}).ID
			// The newest job reads the repository before the session ends. The
			// oldest job is checked after the failed visibility probe.
			addGlanceJob(t, o, ws, "acme/good", "Present after expiry")
			addGlanceJob(t, o, ws, "acme/expired", "Triggers expiry")
			addGlanceJob(t, o, ws, "acme/good", "Present before expiry")
			client := o.h.config.GitHubHTTPClient
			var good, expired int
			o.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/repos/acme/good":
					good++
				case "/repos/acme/expired":
					expired++
					return &http.Response{StatusCode: http.StatusUnauthorized, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
				}
				return client.Do(r)
			})}
			const path = "/v1/afi/glance?timezone=UTC"
			var got api.AfiGlance
			if oracle {
				r := authRequest(httptest.NewRequest("GET", path, nil))
				r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
				got = glanceWithPerProjectReads(t, o, httptest.NewRecorder(), r)
			} else {
				o.do(t, "santosh", "GET", path, -1, nil, 200, &got)
			}
			if got.Counts.UpNext != 1 || good != 1 || expired != 1 {
				t.Fatalf("glance has %d jobs after %d successful checks and %d expired checks", got.Counts.UpNext, good, expired)
			}
		})
	}
}
