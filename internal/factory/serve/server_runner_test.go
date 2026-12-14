package serve

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"

	"testing"
	"testing/synctest"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factoryclient "github.com/Agent-Field/codeaf/internal/factory/client"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/worker"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// memberGitHub stands in for the members' GitHub access: abir has some,
// santosh none until the test gives it.
func memberGitHub(t *testing.T, keys map[string]string, runners ...*workerService) *sync.Mutex {
	t.Helper()
	var mu sync.Mutex
	for _, runner := range runners {
		runner.githubAccess = func() (map[string]bool, error) {
			mu.Lock()
			defer mu.Unlock()
			available := make(map[string]bool)
			for person, key := range keys {
				available[person] = key != ""
			}
			return available, nil
		}
	}
	previous := memberGitHubHook
	memberGitHubHook = func(handle string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return keys[handle], nil
	}
	t.Cleanup(func() { memberGitHubHook = previous })
	return &mu
}

// newServerRunnerOrg is the workstreams org with the Factory model door on,
// so the runner has its service access, and its people still signed in.
func newServerRunnerOrg(t *testing.T) *wsOrg {
	t.Helper()
	o := newWSOrg(t, func(s *factory.Seam) {
		s.Answer = func(int, bool, string) error { return nil }
	})
	id, client := o.h.config.GitHubClientID, o.h.config.GitHubHTTPClient
	o.cfg.FactoryMeter = &FactoryMeterConfig{UpstreamKey: testFactoryKey,
		Services: map[string]string{FactoryRunner: testRunnerToken, "swe-af": testSweafToken, "pr-af": testPrafToken}}
	restartAccessOrg(t, o)
	o.h.config.GitHubClientID, o.h.config.GitHubHTTPClient = id, client
	t.Cleanup(o.h.closeFactoryModels)
	return o
}

func (rg *wsOrg) attachServerRunner(t *testing.T, token string, status int) api.WorkerAttached {
	t.Helper()
	var attached api.WorkerAttached
	// The handle it sends is a person's: the server ignores it.
	rg.request(t, "POST", "/v1/workers/attach", token, api.WorkerAttach{Name: "org runner", Machine: "org-runner", Handle: "santosh", Slots: 2}, status, &attached)
	return attached
}

// THE ORGANIZATION'S SERVER RUNNER registers with the runner's service
// access, under its own service identity, and leases any member's job.
func TestTheServerRunnerAttachesWithItsServiceAccessAndLeasesAnyMembersJob(t *testing.T) {
	rg := newServerRunnerOrg(t)
	memberGitHub(t, map[string]string{"abir": "gh-abir", "mia": "gh-mia"}, rg.h.workers)
	rg.attachServerRunner(t, testSweafToken, http.StatusUnauthorized)
	attached := rg.attachServerRunner(t, testRunnerToken, http.StatusCreated)

	abirs := rg.add(t, "abir")
	var pulled api.WorkerPull
	rg.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 200, &pulled)
	if pulled.Lease.Job != abirs.ID || pulled.Lease.Handle != factory.ServerRunnerHandle {
		t.Fatalf("the server runner's lease = %+v", pulled.Lease)
	}
	// Its second slot takes another member's job.
	mias := rg.add(t, "mia")
	var second api.WorkerAttached
	rg.request(t, "POST", "/v1/workers/attach", testRunnerToken, api.WorkerAttach{Name: "org runner", Machine: "org-runner", Slots: 2, Slot: 2}, 201, &second)
	rg.request(t, "GET", "/v1/workers/pull", second.Credential, nil, 200, &pulled)
	if pulled.Lease.Job != mias.ID {
		t.Fatalf("the server runner's second lease = %+v", pulled.Lease)
	}
	// The roster lists it as the organization's.
	var list api.Runners
	rg.do(t, "owner", "GET", "/v1/runners", -1, nil, 200, &list)
	found := false
	for _, r := range list.Runners {
		if r.ID == "org-runner" {
			found = r.OrgOwned && r.Owner == factory.ServerRunnerHandle
		}
	}
	if !found {
		t.Fatalf("the roster does not list the server runner as the organization's: %+v", list.Runners)
	}
}

// A JOB WHOSE STARTER HAS NO GITHUB ACCESS ASKS THE STARTER rather than
// failing: it waits in Needs you, only the starter may answer, a yes while
// there is still no access is refused, and a yes once there is sends it back
// to the queue for the server runner.
func TestAJobWhoseStarterHasNoGitHubAccessAsksTheStarter(t *testing.T) {
	rg := newServerRunnerOrg(t)
	keys := map[string]string{}
	mu := memberGitHub(t, keys, rg.h.workers)
	attached := rg.attachServerRunner(t, testRunnerToken, http.StatusCreated)
	job := rg.add(t, "santosh")
	rg.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, http.StatusNoContent, nil)
	it, _ := rg.st.Get(job.ID)
	if it.State != factory.StateNeedsYou || it.QKind != factory.QKindGitHubAccess || !strings.Contains(it.Question, "GitHub") {
		t.Fatalf("the job without GitHub access = %s %q %q", it.State, it.QKind, it.Question)
	}
	var shown api.Job
	rg.do(t, "santosh", "GET", "/v1/jobs/"+strconv.Itoa(job.ID), -1, nil, 200, &shown)
	if shown.NeedsYou == nil || shown.NeedsYou.Question == nil || shown.NeedsYou.Question.Kind != factory.QKindGitHubAccess || shown.NeedsYou.WhoCanAnswer != factory.WhoJobPerson {
		t.Fatalf("needs_you = %+v", shown.NeedsYou)
	}
	path := "/v1/jobs/" + strconv.Itoa(job.ID) + "/answer"
	rg.do(t, "abir", "POST", path, -1, map[string]any{"yes": true}, http.StatusForbidden, nil)
	rg.do(t, "santosh", "POST", path, -1, map[string]any{"yes": true}, http.StatusConflict, nil)
	mu.Lock()
	keys["santosh"] = "gh-santosh"
	mu.Unlock()
	rg.do(t, "santosh", "POST", path, -1, map[string]any{"yes": true}, http.StatusOK, nil)
	var pulled api.WorkerPull
	rg.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 200, &pulled)
	if pulled.Lease.Job != job.ID {
		t.Fatalf("after access was added, the lease = %+v", pulled.Lease)
	}
}

// THE JOB'S GIT DOOR carries the member's own GitHub access for the job the
// server runner holds, and nothing for a job it does not hold.
func TestTheJobGitDoorCarriesTheStartersAccessForAHeldJobOnly(t *testing.T) {
	var seen []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pass, _ := r.BasicAuth()
		seen = append(seen, r.URL.Path+" "+pass)
		_, _ = io.WriteString(w, "0000")
	}))
	t.Cleanup(up.Close)
	previous := runnerGitHostsHook
	runnerGitHostsHook = []string{up.URL}
	t.Cleanup(func() { runnerGitHostsHook = previous })
	rg := newServerRunnerOrg(t)
	memberGitHub(t, map[string]string{"abir": "gh-abir", "mia": "gh-mia"}, rg.h.workers)
	attached := rg.attachServerRunner(t, testRunnerToken, http.StatusCreated)
	abirs := rg.add(t, "abir")
	mias := rg.add(t, "mia")
	var pulled api.WorkerPull
	rg.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 200, &pulled)
	held, other := abirs.ID, mias.ID
	if pulled.Lease.Job != abirs.ID {
		held, other = mias.ID, abirs.ID
	}
	host := strings.TrimPrefix(up.URL, "http://")
	door := func(job int, password string) int {
		r := httptest.NewRequest("GET", api.FactoryGitPath+strconv.Itoa(job)+"/"+host+"/acme/api.git/info/refs?service=git-upload-pack", nil)
		r.RemoteAddr = "192.0.2.9:1234"
		r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("runner:"+password)))
		w := httptest.NewRecorder()
		rg.h.ServeHTTP(w, r)
		return w.Code
	}
	if code := door(held, testRunnerToken); code != 200 {
		t.Fatalf("git for the held job = %d", code)
	}
	want := map[int]string{abirs.ID: "gh-abir", mias.ID: "gh-mia"}[held]
	if len(seen) != 1 || seen[0] != "/acme/api.git/info/refs "+want {
		t.Fatalf("upstream saw %q, want the starter's access %q", seen, want)
	}
	otherRepo := func() int {
		r := httptest.NewRequest("GET", api.FactoryGitPath+strconv.Itoa(held)+"/"+host+"/acme/secret.git/info/refs?service=git-upload-pack", nil)
		r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("runner:"+testRunnerToken)))
		w := httptest.NewRecorder()
		rg.h.ServeHTTP(w, r)
		return w.Code
	}
	if code := otherRepo(); code != http.StatusForbidden {
		t.Fatalf("git for another repository through a held job = %d", code)
	}
	if code := door(other, testRunnerToken); code != http.StatusForbidden {
		t.Fatalf("git for a job the runner does not hold = %d", code)
	}
	if code := door(held, testSweafToken); code != http.StatusUnauthorized {
		t.Fatalf("git with another service's access = %d", code)
	}
	if len(seen) != 1 {
		t.Fatalf("a refused request reached the git host: %q", seen)
	}
}

// A NO STOPS the job; the words "stop" stop it even with yes set.
func TestStoppingAJobThatWaitsOnGitHubAccess(t *testing.T) {
	rg := newServerRunnerOrg(t)
	memberGitHub(t, map[string]string{}, rg.h.workers)
	attached := rg.attachServerRunner(t, testRunnerToken, http.StatusCreated)
	job := rg.add(t, "santosh")
	rg.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, http.StatusNoContent, nil)
	rg.do(t, "santosh", "POST", "/v1/jobs/"+strconv.Itoa(job.ID)+"/answer", -1, map[string]any{"yes": true, "words": "stop"}, http.StatusOK, nil)
	it, _ := rg.st.Get(job.ID)
	if !factory.StoppedByPerson(it) {
		t.Fatalf("after stop the job is %s %q", it.State, it.QKind)
	}
}

func TestRunnerAdmissionConcurrentSessionPull(t *testing.T) {
	o := newServerRunnerOrg(t)
	o.h.workers.wait = 250 * time.Millisecond
	org := o.attachServerRunner(t, testRunnerToken, 201)
	personal := attachSessionRunner(t, o.h, o.tokens["abir"], "abir")
	o.add(t, "abir")
	entered, release := make(chan struct{}), make(chan struct{})
	snapshot := o.h.workers.githubAccess
	once := sync.OnceFunc(func() { close(entered); <-release })
	o.h.workers.githubAccess = func() (map[string]bool, error) { once(); return snapshot() }
	pull := func(token string) <-chan int {
		done := make(chan int, 1)
		go func() { done <- identityRequest(o.h, "GET", "/v1/workers/pull", "", token, nil).Code }()
		return done
	}
	a := pull(org.Credential)
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("no access lookup")
	}
	b := pull(personal.Credential)
	select {
	case code := <-b:
		if code != 200 {
			t.Error("personal pull", code)
		}
	case <-time.After(2 * time.Second):
		t.Error("reservation blocked during lookup")
	}
	close(release)
	select {
	case code := <-a:
		if code != 204 {
			t.Error("stale reservation", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stuck pull")
	}
}

func TestHostedRunnerRefresh(t *testing.T) {
	rg := newHostedRig(t)
	rg.cfg.PullWait = time.Second
	rg.cfg.FactoryMeter = &FactoryMeterConfig{UpstreamKey: testFactoryKey, Services: map[string]string{FactoryRunner: testRunnerToken}}
	rg.withServerKey(t, rigServerKey)
	t.Cleanup(rg.h.closeFactoryModels)
	g := &fakeGitHub{t: t, refresh: `{"access_token":"github-new-secret","refresh_token":"github-new-refresh","expires_in":28800}`}
	rg.h.config.GitHubClientID, rg.h.config.GitHubHTTPClient = "client", g.client()
	hash := sessionHash(rg.tokens["abir"])
	rg.h.sessions.mu.Lock()
	s := rg.h.sessions.ids[hash]
	s.githubRefresh, s.githubExpires = "github-refresh-secret", rg.now.Add(8*time.Hour)
	rg.h.sessions.ids[hash] = s
	rg.h.sessions.mu.Unlock()
	srv := httptest.NewServer(rg.h)
	id := rg.create(t, "abir")
	dial(t, srv, rg.tokens["abir"], id).CloseNow()
	srv.Close()
	rg.now = rg.now.Add(9 * time.Hour)
	attached := rg.attachServerRunner(t, testRunnerToken, 201)
	job := rg.add(t, "abir")
	rg.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 200, nil)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pass, _ := r.BasicAuth(); pass != "github-new-secret" {
			t.Error("stale access")
		}
		io.WriteString(w, "0000")
	}))
	defer up.Close()
	old := runnerGitHostsHook
	runnerGitHostsHook = []string{up.URL}
	defer func() { runnerGitHostsHook = old }()
	path := api.FactoryGitPath + strconv.Itoa(job.ID) + "/" + strings.TrimPrefix(up.URL, "http://") + "/acme/api.git/info/refs?service=git-upload-pack"
	w := rg.send("", "GET", path, nil, map[string]string{"Authorization": gitBasic(testRunnerToken)})
	if w.Code != 200 || g.refreshes != 1 {
		t.Fatal("runner did not renew", w.Code, g.refreshes)
	}
}

func TestRunnerAdmissionStartNow(t *testing.T) {
	o := newServerRunnerOrg(t)
	o.h.workers.wait = time.Second
	for i := 1; i <= 2; i++ {
		var a api.WorkerAttached
		o.request(t, "POST", "/v1/workers/attach", testRunnerToken, api.WorkerAttach{Name: "org runner", Machine: "org-runner", Slots: 1, Slot: i}, 201, &a)
		job := o.add(t, "abir")
		if i == 2 {
			o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 204, nil)
			if err := o.st.Update(job.ID, func(it *factory.Item) error { it.OverLimit = true; return nil }); err != nil {
				t.Fatal(err)
			}
		}
		var pull api.WorkerPull
		o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 200, &pull)
		if pull.Lease.Job != job.ID {
			t.Fatal("wrong lease")
		}
	}
}

func TestRunnerRefusalPreservesResults(t *testing.T) {
	o := newServerRunnerOrg(t)
	o.h.workers.wait = time.Second
	a := o.attachServerRunner(t, testRunnerToken, 201)
	g := &fakeGitHub{t: t, refreshStatus: 400, refresh: `{"error":"bad_refresh_token"}`}
	o.h.config.GitHubHTTPClient = g.client()
	hash := sessionHash(o.tokens["abir"])
	s := o.h.sessions.ids[hash]
	s.githubRefresh, s.githubExpires = "github-refresh-secret", o.now.Add(-time.Hour)
	o.h.sessions.ids[hash] = s
	job, err := o.st.Create(factory.Item{
		Title: "proof", Repo: "acme/api", State: factory.StateQueued, Assignee: "abir",
		Stages: []factory.Stage{{Name: "proof", Kind: factory.StageChat, On: true, Until: factory.UntilDone, Max: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	mirror, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(o.h)
	defer server.Close()
	runner := run.New(run.Options{Store: mirror, Exec: map[factory.StageKind]run.Executor{
		factory.StageChat: run.ExecutorFunc(func(context.Context, run.Job) (factory.StageResult, error) {
			result := factory.StageResult{Done: true, Spent: .125, Output: "proof completed"}
			r := httptest.NewRequest("GET", api.FactoryGitPath+strconv.Itoa(job.ID)+"/localhost/acme/api.git/info/refs?service=git-upload-pack", nil)
			r.Header.Set("Authorization", gitBasic(testRunnerToken))
			w := httptest.NewRecorder()
			o.h.ServeHTTP(w, r)
			if w.Code != 403 || strings.TrimSpace(w.Body.String()) != jobGitNoAccess || g.refreshes != 1 {
				t.Error("wrong credential refusal", w.Code)
			}
			return result, nil
		}),
	}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx, worker.Options{
			Dial: func(int) *factoryclient.WorkerClient {
				return factoryclient.Open(server.URL, testRunnerToken).Worker(a.Credential)
			},
			Runner: runner, Mirror: mirror, Slots: 1,
			ReportEvery: 100 * time.Millisecond, BeatEvery: 5 * time.Millisecond,
		})
	}()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		it, err := o.st.Get(job.ID)
		if err == nil && factory.JobLifetimeSpent(it) == .125 && it.Stream != nil && len(it.Stream.Phases) > 0 {
			if result := it.Stream.Phases[0].Result; result != nil && result.Output == "proof completed" {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("pending worker result and cost did not reach the server")
}

func TestRunnerIdleSkipsSnapshot(t *testing.T) {
	o := newServerRunnerOrg(t)
	o.h.workers.wait = 150 * time.Millisecond
	a := o.attachServerRunner(t, testRunnerToken, 201)
	snapshot := o.h.workers.githubAccess
	calls := 0
	o.h.workers.githubAccess = func() (map[string]bool, error) { calls++; return snapshot() }
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 204, nil)
	if calls == 0 {
		t.Fatal("cold pull skipped admission")
	}
	calls = 0
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 204, nil)
	if calls != 0 {
		t.Fatalf("idle pull built %d snapshots", calls)
	}
}

func TestRunnerAdmissionUnresolvedAccessIsRetried(t *testing.T) {
	o := newServerRunnerOrg(t)
	o.h.workers.wait = 100 * time.Millisecond
	a := o.attachServerRunner(t, testRunnerToken, 201)
	job := o.add(t, "abir")
	snapshot := o.h.workers.githubAccess
	o.h.workers.githubAccess = func() (map[string]bool, error) { return nil, io.ErrUnexpectedEOF }
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 204, nil)
	if it, _ := o.st.Get(job.ID); it.State != factory.StateQueued {
		t.Fatal("unknown access asked starter")
	}
	o.h.workers.githubAccess = snapshot
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 200, nil)
}

func TestRunnerAdmissionOwnKey(t *testing.T) {
	rg := newHostedRig(t)
	rg.withServerKey(t, rigServerKey)
	keys := rg.h.config.Hosted.state.keys
	if err := keys.Put("abir", "github", "legacy-copy", "sign-in", rg.now); err != nil {
		t.Fatal(err)
	}
	if err := keys.Put("personal", "github", "own-key", "own", rg.now); err != nil {
		t.Fatal(err)
	}
	rg.request(t, "POST", "/v1/access/revoke-sessions", rg.cfg.AccessToken, nil, 200, nil)
	rg.withServerKey(t, rigServerKey)
	if key, err := rg.h.memberGitHub("abir"); err != nil || key != "legacy-copy" {
		t.Error("lost hosted OAuth access after sign-out and restart")
	}
	access, err := rg.h.runnerGitHubAccess()
	if err != nil || !access["abir"] || !access["personal"] {
		t.Fatal("wrong saved key availability", err)
	}
}

func TestRunnerAdmissionDuringRenewal(t *testing.T) {
	o := newServerRunnerOrg(t)
	o.h.workers.wait = time.Second
	a := o.attachServerRunner(t, testRunnerToken, 201)
	o.add(t, "abir")
	hash := sessionHash(o.tokens["mia"])
	s := o.h.sessions.ids[hash]
	s.githubRefresh, s.githubExpires = "github-refresh-secret", o.now.Add(-time.Hour)
	o.h.sessions.ids[hash] = s
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	g := &fakeGitHub{t: t, refresh: `{"access_token":"next","refresh_token":"another","expires_in":28800}`}
	o.h.config.GitHubHTTPClient = &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-release
		return g.client().Transport.RoundTrip(r)
	})}
	go func() { defer close(done); _, _ = o.h.memberGitHub("mia") }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("no renewal")
	}
	pulled := make(chan int, 1)
	go func() { pulled <- identityRequest(o.h, "GET", "/v1/workers/pull", "", a.Credential, nil).Code }()
	select {
	case code := <-pulled:
		if code != 200 {
			t.Error("pull", code)
		}
	case <-time.After(2 * time.Second):
		t.Error("pull blocked on renewal")
		close(release)
		<-done
		<-pulled
		return
	}
	close(release)
	<-done
}

func TestRunnerAdmissionDeadline(t *testing.T) {
	o := newServerRunnerOrg(t)
	o.h.workers.wait = 100 * time.Millisecond
	a := o.attachServerRunner(t, testRunnerToken, 201)
	job := o.add(t, "abir")
	snapshot := o.h.workers.githubAccess
	o.h.workers.githubAccess = func() (map[string]bool, error) { time.Sleep(150 * time.Millisecond); return snapshot() }
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 204, nil)
	if held, err := o.h.workers.desk.HasLiveHold(job.ID); held || err != nil {
		t.Fatal("late reservation")
	}
}

func TestRunnerAdmissionSavedTier(t *testing.T) {
	o := newServerRunnerOrg(t)
	a := o.attachServerRunner(t, testRunnerToken, 201)
	job := o.add(t, "abir")
	if err := o.st.Update(job.ID, func(it *factory.Item) error {
		it.Origin, it.Author, it.Num, it.Tier = factory.OriginForge, "visitor", 17, ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	o.st.SetTierResolver(func(ctx context.Context, it factory.Item) (factory.Tier, time.Time, error) {
		close(entered)
		select {
		case <-release:
			return factory.TierCollab, time.Time{}, nil
		case <-ctx.Done():
			return "", time.Time{}, ctx.Err()
		}
	})
	o.h.workers.wait = 150 * time.Millisecond
	first := make(chan int, 1)
	go func() { first <- identityRequest(o.h, "GET", "/v1/workers/pull", "", a.Credential, nil).Code }()
	select {
	case code := <-first:
		if code != 204 {
			t.Errorf("unresolved pull = %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pull waited for author lookup")
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no background lookup")
	}
	if o.h.workers.idle[a.WorkerID] != (idleLook{}) {
		t.Fatal("unresolved job was cached as idle")
	}
	unblock()
	if it, err := o.st.Get(job.ID); err != nil || it.Tier != factory.TierCollab {
		t.Fatal("author not resolved")
	}
	var pull api.WorkerPull
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 200, &pull)
	if pull.Lease.Job != job.ID || api.ToItem(pull.Job).RefusesWrite() {
		t.Fatal("authorized author lost write access")
	}
}

func TestRunnerRetriesQuietTier(t *testing.T) {
	o := newServerRunnerOrg(t)
	a := o.attachServerRunner(t, testRunnerToken, 201)
	job := o.add(t, "abir")
	if err := o.st.Update(job.ID, func(it *factory.Item) error {
		it.Origin, it.Author, it.Num, it.Tier = factory.OriginForge, "visitor", 17, ""
		// Keep the saved wait stable when the store projects a lookup failure.
		it.Failure = &factory.Failure{Code: factory.CodeToolError, Summary: "previous attempt failed", Next: factory.FailureStopped}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	o.st.SetTierResolver(func(context.Context, factory.Item) (factory.Tier, time.Time, error) {
		calls++
		if calls == 1 {
			return "", time.Time{}, io.ErrUnexpectedEOF
		}
		return factory.TierCollab, time.Time{}, nil
	})
	synctest.Test(t, func(t *testing.T) {
		h := &Handler{config: o.h.config, seam: o.h.seam}
		h.config.Now = time.Now
		defer func() {
			if h.jobsTimer != nil {
				h.jobsTimer.Stop()
			}
		}()
		pass := func() {
			h.scheduleTierSettlement()
			time.Sleep(2 * workerSettleEvery)
			synctest.Wait()
		}
		pass()
		pass()
		if calls != 1 {
			t.Fatal("first lookup count", calls)
		}
		if !h.floorUnchanged() {
			t.Error("unchanged floor was not cached during tier backoff")
		}
		time.Sleep(time.Minute)
		if h.floorUnchanged() {
			t.Error("idle look outlived the tier retry")
		}
		pass()
		if calls != 2 {
			t.Fatal("lookup count after backoff", calls)
		}
	})
	var pull api.WorkerPull
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 200, &pull)
	if pull.Lease.Job != job.ID || api.ToItem(pull.Job).RefusesWrite() {
		t.Fatal("recovered job did not dispatch with write access")
	}
}

func TestRunnerApprovalOnly(t *testing.T) {
	o := newServerRunnerOrg(t)
	a := o.attachServerRunner(t, testRunnerToken, 201)
	job := o.add(t, "abir")
	if err := o.st.Update(job.ID, func(it *factory.Item) error {
		it.Origin, it.Author, it.Num, it.Tier = factory.OriginForge, "visitor", 17, ""
		it.Stages = []factory.Stage{{Name: "approve", Kind: factory.StageGate, On: true}, {Name: "write", On: false}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	o.h.workers.wait = time.Second
	var pull api.WorkerPull
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 200, &pull)
	if pull.Lease.Job != job.ID || !api.ToItem(pull.Job).RefusesWrite() {
		t.Fatal("expected the gate job without write access")
	}
}

func TestRunnerTierBackoffListings(t *testing.T) {
	o := newServerRunnerOrg(t)
	a := o.attachServerRunner(t, testRunnerToken, 201)
	job := o.add(t, "abir")
	if err := o.st.Update(job.ID, func(it *factory.Item) error {
		it.Origin, it.Author, it.Num, it.Tier = factory.OriginForge, "visitor", 17, ""
		it.Failure = &factory.Failure{Code: factory.CodeToolError, Summary: "previous attempt failed", Next: factory.FailureStopped}
		it.Stages = []factory.Stage{{Name: "approve", Kind: factory.StageGate, On: true}, {Name: "write", On: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	o.st.SetTierResolver(func(context.Context, factory.Item) (factory.Tier, time.Time, error) {
		return "", o.now.Add(time.Hour), io.ErrUnexpectedEOF
	})
	o.h.settleJobs(false, nil)
	o.h.settleJobs(false, nil)
	if !o.h.floorUnchanged() {
		t.Fatal("expected cached tier backoff")
	}
	before := o.st.SharedListings()
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 204, nil)
	time.Sleep(workerSettleEvery + 100*time.Millisecond)
	if n := o.st.SharedListings() - before; n != 0 {
		t.Fatalf("pull during backoff caused %d full listings", n)
	}
}

func TestRunnerGitDuringRefreshOutage(t *testing.T) {
	o := newServerRunnerOrg(t)
	attached := o.attachServerRunner(t, testRunnerToken, 201)
	job := o.add(t, "abir")
	o.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 200, nil)

	g := &fakeGitHub{t: t, refreshStatus: 503}
	o.h.config.GitHubHTTPClient = g.client()
	hash := sessionHash(o.tokens["abir"])
	o.h.sessions.mu.Lock()
	s := o.h.sessions.ids[hash]
	s.githubRefresh, s.githubExpires = "github-refresh-secret", o.now.Add(time.Second)
	o.h.sessions.ids[hash] = s
	o.h.sessions.mu.Unlock()

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pass, ok := r.BasicAuth(); !ok || pass == "" || pass != s.githubToken {
			t.Error("git did not use the member's current token")
		}
		io.WriteString(w, "0000")
	}))
	defer up.Close()
	old := runnerGitHostsHook
	runnerGitHostsHook = []string{up.URL}
	defer func() { runnerGitHostsHook = old }()
	path := api.FactoryGitPath + strconv.Itoa(job.ID) + "/" + strings.TrimPrefix(up.URL, "http://") + "/acme/api.git/info/refs?service=git-upload-pack"
	git := func() int {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", gitBasic(testRunnerToken))
		w := httptest.NewRecorder()
		o.h.ServeHTTP(w, r)
		return w.Code
	}
	if code := git(); code != 200 || g.refreshes != 1 {
		t.Errorf("before expiry: git %d, refreshes %d", code, g.refreshes)
	}
	o.now = o.now.Add(2 * time.Second)
	if code := git(); code != 403 || g.refreshes != 2 {
		t.Errorf("after expiry: git %d, refreshes %d", code, g.refreshes)
	}
}

func TestServerRunnerSkipsIncompatibleRetryQuote(t *testing.T) {
	rg := newServerRunnerOrg(t)
	memberGitHub(t, map[string]string{"abir": "gh-abir"}, rg.h.workers)
	job := rg.add(t, "abir")
	if err := rg.st.Update(job.ID, func(it *factory.Item) error {
		it.ModelQuote = &factory.JobModelQuote{ID: "retry", Model: "pin/approved", USD: 1}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"pin/moved", "pin/approved"} {
		var attached api.WorkerAttached
		rg.request(t, "POST", "/v1/workers/attach", testRunnerToken, api.WorkerAttach{Name: "org runner", Machine: "org-runner", Model: model}, 201, &attached)
		r := httptest.NewRequest("GET", "/v1/workers/pull", nil)
		r.Header.Set("Authorization", "Bearer "+attached.Credential)
		r.Header.Set(api.WorkerModelQuoteHeader, "1")
		r.Header.Set(api.QuotedRetryHeader, "1")
		w := httptest.NewRecorder()
		rg.h.ServeHTTP(w, r)
		if model == "pin/moved" && w.Code != 204 || model == "pin/approved" && w.Code != 200 {
			t.Fatalf("pull on %s = %d", model, w.Code)
		}
	}
}

func TestHostedQuoteRequiresCurrentDoorOnPull(t *testing.T) {
	rg := newServerRunnerOrg(t)
	memberGitHub(t, map[string]string{"abir": "gh-abir"}, rg.h.workers)
	attached := rg.attachServerRunner(t, testRunnerToken, 201)
	job := rg.add(t, "abir")
	if err := rg.st.Update(job.ID, func(it *factory.Item) error {
		it.ModelQuote = &factory.JobModelQuote{ID: "retry", Model: "pin/approved", USD: 1, Rates: &factory.JobQuoteRates{Prompt: 10, Completion: 100}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pull := func(version string, want int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/v1/workers/pull", nil)
		r.Header.Set("Authorization", "Bearer "+attached.Credential)
		r.Header.Set(api.WorkerModelQuoteHeader, "1")
		r.Header.Set(api.QuotedRetryHeader, "1")
		r.Header.Set(provider.FactoryQuoteHeader, version)
		w := httptest.NewRecorder()
		rg.h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("pull %q = %d, want %d", version, w.Code, want)
		}
	}
	pull("", 204)
	pull("openrouter-v1", 204)
	pull(provider.FactoryQuoteVersion, 200)
	rg.request(t, "POST", "/v1/workers/attach", testRunnerToken, api.WorkerAttach{Name: "old runner", Machine: "legacy"}, 201, &attached)
	rg.add(t, "abir")
	pull("", 200)
}
