package serve

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

// orgRepoScene is a password-only organization (film D10): santosh is the
// operator, abir can edit the Webhook workstream and kim can only view it.
// The server's own GitHub grant has read acme/api and acme/web; nothing is on.
type orgRepoScene struct {
	*pwOrg
	santosh, abir, kim string
	ws                 api.Workstream
}

func newOrgRepoScene(t *testing.T, extra ...func(*factory.Seam, *store.Store)) *orgRepoScene {
	t.Helper()
	o := newPWOrgWith(t, func(s *factory.Seam, st *store.Store) {
		s.NewJob = func(repo, title, _ string) (int, error) {
			it, err := st.Create(factory.Item{Repo: repo, Title: title, State: factory.StateNew})
			return it.ID, err
		}
		for _, configure := range extra {
			configure(s, st)
		}
		s.Repos = func(context.Context) ([]string, []factory.RepoInfo, error) {
			watched, err := st.Repos()
			saved, _ := st.AvailableRepos()
			return watched, saved.Repos, err
		}
	})
	if err := o.st.SetAvailableRepos(store.AvailableRepos{Identity: "acme-bot", Credential: "grant", ReadAt: o.clock(),
		Repos: []factory.RepoInfo{{Full: "acme/api", Owner: "acme", Name: "api"}, {Full: "acme/web", Owner: "acme", Name: "web"}}}); err != nil {
		t.Fatal(err)
	}
	sc := &orgRepoScene{pwOrg: o}
	sc.santosh = o.signUp(o.operatorLink(), "santosh", pwOperator)
	sc.abir = o.signUp(o.invite(sc.santosh), "abir", pwAbir)
	sc.kim = o.signUp(o.invite(sc.santosh), "kim", "a quiet harbour at low tide")
	if w := o.do("POST", "/v1/workstreams", sc.santosh, api.WorkstreamNew{Name: "Webhook reliability"}, ""); w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &sc.ws) != nil {
		t.Fatalf("workstream = %d %s", w.Code, w.Body)
	}
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}, {Kind: "person", ID: "kim", Role: "view"}}
	if w := o.do("PUT", "/v1/workstreams/"+sc.ws.ID+"/shares", sc.santosh, api.WorkstreamSharesPut{Shares: &shares, Rev: &sc.ws.Rev}, ""); w.Code != 200 {
		t.Fatalf("shares = %d %s", w.Code, w.Body)
	}
	return sc
}

// turnOn is the operator turning repo on in Repos.
func (sc *orgRepoScene) turnOn(t *testing.T, repo string) {
	t.Helper()
	if w := sc.do("PUT", "/v1/repos/"+repo, sc.santosh, map[string]any{"on": true}, ""); w.Code != 200 {
		t.Fatalf("operator turns %s on = %d %s", repo, w.Code, w.Body)
	}
}

// pickable is the repositories who's queue offers to make a job on.
func (sc *orgRepoScene) pickable(t *testing.T, token string) []string {
	t.Helper()
	w := sc.do("GET", "/v1/queue", token, nil, "")
	var q struct {
		Repos []struct {
			Name string `json:"name"`
		} `json:"repos"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &q) != nil {
		t.Fatalf("queue = %d %s", w.Code, w.Body)
	}
	var out []string
	for _, r := range q.Repos {
		out = append(out, r.Name)
	}
	return out
}

// A PASSWORD MEMBER MAKES A JOB ON THE ORGANIZATION'S REPOSITORY: once the
// operator turns acme/api on, abir (no GitHub at all) is offered it, makes a
// job in the workstream abir can edit, and the job is in that workstream.
func TestAPasswordMemberMakesAJobOnAnOrganizationRepository(t *testing.T) {
	sc := newOrgRepoScene(t)
	if got := sc.pickable(t, sc.abir); len(got) != 0 {
		t.Fatalf("before anything is on abir is offered %q", got)
	}
	sc.turnOn(t, "acme/api")
	if got := sc.pickable(t, sc.abir); !slices.Equal(got, []string{"acme/api"}) {
		t.Fatalf("abir is offered %q; want only acme/api (acme/web is not on)", got)
	}
	w := sc.do("POST", "/v1/jobs", sc.abir, api.NewJob{Repo: "acme/api", Title: "Retry webhook deliveries", Source: factory.AskApp, Workstream: sc.ws.ID}, "")
	if w.Code != 201 {
		t.Fatalf("abir's job = %d %s", w.Code, w.Body)
	}
	var made struct{ ID int }
	_ = json.Unmarshal(w.Body.Bytes(), &made)
	ws, ok, err := sc.st.Workstream(sc.ws.ID)
	if err != nil || !ok || !slices.Contains(ws.Jobs, made.ID) {
		t.Fatalf("workstream jobs = %v (%v); want job %d in it", ws.Jobs, err, made.ID)
	}
	// kim, who views the workstream, reads the job abir made there.
	if w := sc.do("GET", "/v1/jobs/"+itoa(made.ID), sc.kim, nil, ""); w.Code != 200 {
		t.Fatalf("kim reads the job = %d %s", w.Code, w.Body)
	}
	// A repository the operator did not turn on is still nobody's to use.
	if w := sc.do("POST", "/v1/jobs", sc.abir, api.NewJob{Repo: "acme/web", Title: "x", Workstream: sc.ws.ID}, ""); w.Code != 404 {
		t.Fatalf("a job on acme/web, which is off = %d %s", w.Code, w.Body)
	}
}

// A VIEW-ONLY MEMBER SEES THE JOBS AND MAKES NONE: kim is refused in the
// workstream kim only views, and refused outside any workstream, because kim
// reads acme/api only through the organization. The refusal names what exists:
// kim, who edits no workstream, is told to ask for edit or ask the operator;
// abir, who edits one, is told to choose it (Factory film D22).
func TestAViewOnlyMemberCannotMakeAJobOnAnOrganizationRepository(t *testing.T) {
	sc := newOrgRepoScene(t)
	sc.turnOn(t, "acme/api")
	if w := sc.do("POST", "/v1/jobs", sc.kim, api.NewJob{Repo: "acme/api", Title: "mine", Workstream: sc.ws.ID}, ""); w.Code != 403 {
		t.Fatalf("kim in a workstream kim views = %d %s", w.Code, w.Body)
	}
	w := sc.do("POST", "/v1/jobs", sc.kim, api.NewJob{Repo: "acme/api", Title: "mine"}, "")
	if w.Code != 403 || !strings.Contains(w.Body.String(), NewJobNoWorkstream) {
		t.Fatalf("kim outside any workstream = %d %s", w.Code, w.Body)
	}
	// abir too must name the workstream: the organization's repository is not
	// a place to leave a job nobody's workstream holds.
	if w := sc.do("POST", "/v1/jobs", sc.abir, api.NewJob{Repo: "acme/api", Title: "loose"}, ""); w.Code != 403 || !strings.Contains(w.Body.String(), NewJobNeedsWorkstream) {
		t.Fatalf("abir outside any workstream = %d %s", w.Code, w.Body)
	}
	items, _ := sc.st.List()
	if len(items) != 0 {
		t.Fatalf("a refused create left %d jobs", len(items))
	}
	// The operator may make one anywhere.
	if w := sc.do("POST", "/v1/jobs", sc.santosh, api.NewJob{Repo: "acme/api", Title: "operator's", Source: factory.AskApp}, ""); w.Code != 201 {
		t.Fatalf("operator = %d %s", w.Code, w.Body)
	}
}

// ONLY THE OPERATOR TURNS A REPOSITORY ON OR OFF FOR THE ORGANIZATION. The
// operator, signed in with a password, sees what the server's grant reached;
// a member sees none of it until it is on, and is refused either way.
func TestOnlyTheOperatorTurnsAnOrganizationRepositoryOn(t *testing.T) {
	sc := newOrgRepoScene(t)
	read := func(token string) (watched, available []string) {
		t.Helper()
		w := sc.do("GET", "/v1/repos", token, nil, "")
		var out struct {
			Watched   []string `json:"watched"`
			Available []struct {
				Full string `json:"full"`
			} `json:"available"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("repos = %d %s", w.Code, w.Body)
		}
		for _, r := range out.Available {
			available = append(available, r.Full)
		}
		return out.Watched, available
	}
	if _, got := read(sc.santosh); !slices.Equal(got, []string{"acme/api", "acme/web"}) {
		t.Fatalf("the operator's Repos offers %q", got)
	}
	if _, got := read(sc.abir); len(got) != 0 {
		t.Fatalf("abir's Repos offers %q before anything is on", got)
	}
	if w := sc.do("PUT", "/v1/repos/acme/api", sc.abir, map[string]any{"on": true}, ""); w.Code != 403 {
		t.Fatalf("abir turns a repository on = %d %s", w.Code, w.Body)
	}
	if w := sc.do("PUT", "/v1/repos", sc.abir, map[string]any{"repos": []string{"acme/api"}}, ""); w.Code != 403 {
		t.Fatalf("abir sets the whole list = %d %s", w.Code, w.Body)
	}
	if watched, _ := read(sc.santosh); len(watched) != 0 {
		t.Fatalf("a refused turn-on left %q on", watched)
	}
	sc.turnOn(t, "acme/api")
	if watched, available := read(sc.abir); !slices.Equal(watched, []string{"acme/api"}) || !slices.Equal(available, []string{"acme/api"}) {
		t.Fatalf("abir after the turn-on reads watched %q available %q", watched, available)
	}
	if w := sc.do("PUT", "/v1/repos/acme/api", sc.abir, map[string]any{"on": false}, ""); w.Code != 403 {
		t.Fatalf("abir turns it off = %d %s", w.Code, w.Body)
	}
}

// A PERSON'S OWN GITHUB TOKEN FILTERS EXACTLY AS BEFORE, and the
// organization's repositories are added to it: mia's token reads acme/mine
// and nothing else; mia sees acme/mine, the organization's acme/api, and not
// acme/secret, which is neither. A job on a repository mia's own token reads
// still needs no workstream.
func TestAPersonsOwnTokenStillFiltersAndTheOrganizationOnlyAdds(t *testing.T) {
	sc := newOrgRepoScene(t)
	g := &fakeGitHub{t: t, login: "mia", repoStatus: 404}
	sc.h.config.GitHubClientID, sc.h.config.GitHubHTTPClient = "client", g.client()
	row, err := tokens.Mint()
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Add(sc.cfg.TokensPath, row); err != nil {
		t.Fatal(err)
	}
	mia := signInHandle(t, sc.h, g, &sc.now, "mia", row.Token)
	asked := map[string]int{}
	sc.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
		asked[r.URL.Path]++
		status := http.StatusNotFound
		if r.URL.Path == "/repos/acme/mine" || r.URL.Path == "/repos/acme/api" {
			status = http.StatusOK
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}, Request: r}, nil
	})}
	sc.turnOn(t, "acme/api")
	var made []factory.Item
	for _, it := range []factory.Item{{Repo: "acme/mine", Title: "on mine", State: factory.StateQueued}, {Repo: "acme/secret", Title: "on secret", State: factory.StateQueued}} {
		it, err := sc.st.Create(it)
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, it)
	}
	if got := sc.pickable(t, mia); !slices.Equal(got, []string{"acme/api"}) {
		t.Fatalf("mia is offered %q; want the organization's acme/api", got)
	}
	if w := sc.do("GET", "/v1/jobs/"+itoa(made[0].ID), mia, nil, ""); w.Code != 200 {
		t.Fatalf("mia reads the job on acme/mine = %d %s", w.Code, w.Body)
	}
	if w := sc.do("GET", "/v1/jobs/"+itoa(made[1].ID), mia, nil, ""); w.Code != 404 {
		t.Fatalf("mia reads the job on acme/secret = %d %s", w.Code, w.Body)
	}
	if asked["/repos/acme/secret"] == 0 || asked["/repos/acme/mine"] == 0 {
		t.Fatalf("mia's own token was not asked: %v", asked)
	}
	// mia's own token reads acme/api, so a job on it needs no workstream: the
	// organization's path only ever adds.
	if w := sc.do("POST", "/v1/jobs", mia, api.NewJob{Repo: "acme/api", Title: "own", Source: factory.AskApp}, ""); w.Code != 201 {
		t.Fatalf("a job on a repository mia's own token reads = %d %s", w.Code, w.Body)
	}
	if w := sc.do("POST", "/v1/jobs", mia, api.NewJob{Repo: "acme/secret", Title: "x"}, ""); w.Code != 404 {
		t.Fatalf("a job on acme/secret = %d %s", w.Code, w.Body)
	}
}

// THE QUEUE SAYS WHICH REPOSITORIES NEED A WORKSTREAM: abir reads acme/api only
// through the organization, so the queue marks it and the New job sheet asks
// for a workstream before Add to Backlog; the operator's queue never marks it
// (Factory film D22).
func TestTheQueueMarksARepositoryReadOnlyThroughTheOrganization(t *testing.T) {
	sc := newOrgRepoScene(t)
	sc.turnOn(t, "acme/api")
	marked := func(token string) map[string]bool {
		w := sc.do("GET", "/v1/queue", token, nil, "")
		var q struct {
			Repos []struct {
				Name            string `json:"name"`
				NeedsWorkstream bool   `json:"needs_workstream"`
			} `json:"repos"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &q) != nil {
			t.Fatalf("queue = %d %s", w.Code, w.Body)
		}
		out := map[string]bool{}
		for _, r := range q.Repos {
			out[r.Name] = r.NeedsWorkstream
		}
		return out
	}
	if got := marked(sc.abir); !got["acme/api"] {
		t.Fatalf("abir's queue marks %v; want acme/api to need a workstream", got)
	}
	for name, needs := range marked(sc.santosh) {
		if needs {
			t.Fatalf("the operator's queue marks %s as needing a workstream", name)
		}
	}
}

func TestTeamPolicyConstrainsRepositoryAndPipelineAtJobCreation(t *testing.T) {
	sc := newOrgRepoScene(t, func(s *factory.Seam, _ *store.Store) {
		s.Launch = func(int) error { t.Error("the team policy must refuse Start"); return nil }
	})
	sc.turnOn(t, "acme/api")
	var team api.Team
	if w := sc.do("POST", "/v1/teams", sc.santosh, map[string]string{"name": "Platform"}, ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &team) != nil {
		t.Fatalf("team: %d %s", w.Code, w.Body)
	}
	if w := sc.do("PUT", "/v1/teams/"+team.ID+"/members/abir", sc.santosh, nil, ""); w.Code != 200 {
		t.Fatalf("member: %d %s", w.Code, w.Body)
	}
	var ws api.Workstream
	if w := sc.do("POST", "/v1/workstreams", sc.abir, api.WorkstreamNew{Name: "Platform project", Owner: &api.WorkstreamOwner{Kind: "team", ID: team.ID}}, ""); w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &ws) != nil {
		t.Fatalf("project: %d %s", w.Code, w.Body)
	}
	run := func(status int) *httptest.ResponseRecorder {
		t.Helper()
		w := sc.do("POST", "/v1/jobs", sc.abir, api.NewJob{Repo: "acme/api", Title: "Build", Source: factory.AskApp, Workstream: ws.ID}, "")
		if w.Code != status {
			t.Fatalf("job: got %d, want %d: %s", w.Code, status, w.Body)
		}
		return w
	}
	set := func(revision int, body string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPut, "/v1/teams/"+team.ID+"/resources", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+sc.santosh)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("If-Match", strconv.Itoa(revision))
		w := httptest.NewRecorder()
		sc.h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("policy: %d %s", w.Code, w.Body)
		}
	}
	set(0, `{"repos":[]}`)
	run(403)
	set(1, `{"repos":["acme/api"],"pipelines":[]}`)
	run(403)
	r := httptest.NewRequest(http.MethodPut, "/v1/teams/"+team.ID+"/resources", strings.NewReader(`{"pipelines":["acme/api:default"]}`))
	r.Header.Set("Authorization", "Bearer "+sc.santosh)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("If-Match", "2")
	w := httptest.NewRecorder()
	sc.h.ServeHTTP(w, r)
	if w.Code != 422 {
		t.Fatalf("ambiguous default policy: %d %s", w.Code, w.Body)
	}
	set(2, `{"pipelines":null}`)
	var made api.JobCreated
	if err := json.Unmarshal(run(201).Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	if err := sc.st.Update(made.ID, func(it *factory.Item) error {
		it.State, it.DoneHow, it.DoneAt = factory.StateDismissed, "dropped", sc.clock()
		it.SelectedPipeline = "checks"
		it.Stages = []factory.Stage{{Name: "named-check", On: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.st.PatchOrgTeamResourcePolicy(team.ID, 3, map[string][]string{"pipelines": {"acme/api:checks"}}); err != nil {
		t.Fatal(err)
	}
	path := "/v1/jobs/" + strconv.Itoa(made.ID)
	if w := sc.do("POST", path+"/restore", sc.abir, nil, ""); w.Code != 200 {
		t.Fatalf("Bring back: %d %s", w.Code, w.Body)
	}
	if w := sc.do("POST", path+"/run", sc.abir, nil, ""); w.Code != 403 {
		t.Errorf("Start after Bring back: %d %s, want the default pipeline refused", w.Code, w.Body)
	}
	if it, err := sc.st.Get(made.ID); err != nil || it.SelectedPipeline != "default" {
		t.Fatalf("restored job pipeline = %q, err = %v", it.SelectedPipeline, err)
	}
	if err := sc.st.Update(made.ID, func(it *factory.Item) error {
		it.State, it.DoneHow, it.DoneAt = factory.StateDismissed, "dropped", sc.clock()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if w := sc.do("POST", path+"/run-as-new", sc.abir, nil, ""); w.Code != 403 {
		t.Fatalf("Run as new: %d %s, want the source team's restriction", w.Code, w.Body)
	}
}

func TestNamedWorkstreamChatHandoffBindsRevisionAndReplaysOneQueuedJob(t *testing.T) {
	var beforeQueue func()
	var desk *lease.Desk
	sc := newOrgRepoScene(t, func(s *factory.Seam, st *store.Store) {
		var err error
		desk, err = lease.Open(st, lease.Options{})
		if err != nil {
			t.Fatal(err)
		}
		real := factory.LocalSeam(st, time.Now(), factory.WithRunner(lease.NewDoors(desk)))
		s.Launch = real.Launch
		s.NewJobQueued = func(ctx context.Context, repo, title, words string, stamp func(*factory.Item) error, at time.Time) (factory.Item, error) {
			if beforeQueue != nil {
				beforeQueue()
			}
			return real.NewJobQueued(ctx, repo, title, words, stamp, at)
		}
	})
	sc.turnOn(t, "acme/api")
	assignee := "abir"
	body := api.NewJob{Repo: "acme/api", Title: "Retry deliveries", Text: "Saved conversation",
		Source: "hand-off", FromRef: &factory.SourceRef{Kind: "agent", ID: "chat", Title: "Prior chat"},
		Start: "now", Workstream: sc.ws.ID, Assignee: &assignee}
	post := func(path, token, client string, want int, out any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set(api.JobCreateClientIDHeader, client)
		w := httptest.NewRecorder()
		sc.h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s = %d, want %d: %s", path, w.Code, want, w.Body)
		}
		if want == http.StatusConflict && !strings.Contains(w.Body.String(), "fresh client_id") {
			t.Fatalf("stale quote did not explain recovery: %s", w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	const stale = "100c9875-444f-4ac5-acf5-d3b6d665988c"
	const client = "6713e10a-fb0b-443e-b9b1-2b3f15cb4c53"
	var q api.ChatHandoffQuote
	post(api.ChatHandoffQuotePath, sc.kim, stale, http.StatusForbidden, nil)
	post(api.ChatHandoffQuotePath, sc.abir, stale, http.StatusOK, &q)
	// Change the workstream after the handler has read it but before the
	// admission takes the writer lock.
	beforeQueue = func() {
		if _, err := sc.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
			return []string{sc.ws.ID}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	body.HandoffQuote = q.ID
	post("/v1/jobs", sc.abir, stale, http.StatusConflict, nil)
	beforeQueue = nil
	post("/v1/jobs", sc.abir, stale, http.StatusConflict, nil)
	body.HandoffQuote = ""
	post(api.ChatHandoffQuotePath, sc.abir, stale, http.StatusOK, &q)
	body.HandoffQuote = q.ID
	post("/v1/jobs", sc.abir, stale, http.StatusConflict, nil)
	if items, err := sc.st.List(); err != nil || len(items) != 0 {
		t.Fatalf("refusal left jobs: %v, %v", items, err)
	}
	body.HandoffQuote = ""
	post(api.ChatHandoffQuotePath, sc.abir, client, http.StatusOK, &q)
	body.HandoffQuote = q.ID
	var made, replay api.JobCreated
	// Fail the first publication after SQLite has committed the admission.
	lock := filepath.Join(sc.st.Root(), "1.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	post("/v1/jobs", sc.abir, client, http.StatusInternalServerError, nil)
	if _, err := os.Stat(sc.st.ItemPath(1)); !os.IsNotExist(err) {
		t.Fatalf("blocked publication exposed a queue file: %v", err)
	}
	other, err := sc.st.Create(factory.Item{Repo: "acme/api", Title: "Unrelated", State: factory.StateQueued, Assignee: "abir", Cap: 10})
	if err != nil {
		t.Fatal(err)
	}
	if items, err := sc.st.List(); err != nil || len(items) != 1 || items[0].ID != other.ID {
		t.Fatalf("unrelated listing = %v, %v", items, err)
	}
	if held, err := desk.Pull(lease.Worker{ID: "worker", Handle: "abir"}); err != nil || held.Job != other.ID {
		t.Fatalf("unrelated pull = %+v, %v", held, err)
	}
	project := sc.do("POST", "/v1/workstreams", sc.santosh, api.WorkstreamNew{Name: "Unrelated"}, "")
	if project.Code != http.StatusCreated {
		t.Fatalf("unrelated workstream write = %d %s", project.Code, project.Body)
	}
	var pending api.JobCreateStatus
	w := sc.do(http.MethodGet, "/v1/jobs/create-status?client_id="+client, sc.abir, nil, "")
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &pending) != nil || pending.State != "pending" {
		t.Fatalf("blocked status = %d %s", w.Code, w.Body)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	var status api.JobCreateStatus
	w = sc.do(http.MethodGet, "/v1/jobs/create-status?client_id="+client, sc.abir, nil, "")
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &status) != nil || status.State != "created" || status.Job != 1 {
		t.Fatalf("recovery status = %d %s", w.Code, w.Body)
	}
	post("/v1/jobs", sc.abir, client, http.StatusCreated, &made)
	sc.advance(3 * time.Minute)
	post("/v1/jobs", sc.abir, client, http.StatusCreated, &replay)
	items, err := sc.st.List()
	if err != nil || len(items) != 2 || made.ID != status.Job || replay.ID != made.ID || replay.ClientID != client {
		t.Fatalf("jobs %v, receipts %+v and %+v, error %v", items, made, replay, err)
	}
	job, err := sc.st.Get(made.ID)
	if err != nil || job.State != factory.StateQueued || job.Ask.Text != body.Text {
		t.Fatalf("recovered job = %+v, %v", job, err)
	}
	if job.SelectedPipeline != "default" {
		t.Fatalf("recovered job selected pipeline = %q, want default", job.SelectedPipeline)
	}
	ws, found, err := sc.st.Workstream(sc.ws.ID)
	if err != nil || !found || !slices.Equal(ws.Jobs, []int{made.ID}) {
		t.Fatalf("membership %v, found %v, error %v", ws.Jobs, found, err)
	}
	events, err := sc.cfg.Record.Since(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var added, started int
	for _, e := range events {
		if e.Kind == record.WorkstreamChanged && e.Verb == "added job" && e.Object == "workstream:"+sc.ws.ID {
			added++
		}
		if e.Kind == record.AutoStarted && e.Job == made.ID {
			started++
		}
	}
	if added != 1 || started != 1 {
		t.Fatalf("recovered audit counts = added %d, started %d", added, started)
	}
}
