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
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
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

func TestRunnerAdmissionRefreshRefused(t *testing.T) {
	for _, failedSave := range []bool{false, true} {
		o := newServerRunnerOrg(t)
		o.h.workers.wait = time.Second
		a := o.attachServerRunner(t, testRunnerToken, 201)
		g := &fakeGitHub{t: t, refreshStatus: 400, refresh: `{"error":"bad_refresh_token"}`}
		o.h.config.GitHubHTTPClient = g.client()
		for _, person := range []string{"abir", "mia"} {
			hash := sessionHash(o.tokens[person])
			s := o.h.sessions.ids[hash]
			s.githubRefresh, s.githubExpires = "github-refresh-secret", o.now.Add(-time.Hour)
			o.h.sessions.ids[hash] = s
			o.add(t, person)
		}
		var pull api.WorkerPull
		o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 200, &pull)
		if g.refreshes != 0 {
			t.Fatal("pull renewed access")
		}
		if failedSave {
			o.h.sessions.path = t.TempDir()
		}
		job := pull.Lease.Job
		r := httptest.NewRequest("GET", api.FactoryGitPath+strconv.Itoa(job)+"/localhost/acme/api.git/info/refs?service=git-upload-pack", nil)
		r.Header.Set("Authorization", gitBasic(testRunnerToken))
		w := httptest.NewRecorder()
		o.h.ServeHTTP(w, r)
		if failedSave && (o.h.sessions.err == nil || !strings.Contains(w.Body.String(), "storage")) {
			t.Error("missing storage error")
		}
		it, _ := o.st.Get(job)
		held, err := o.h.workers.desk.HasLiveHold(job)
		if w.Code != 403 || g.refreshes != 1 || held || err != nil || it.State != factory.StateNeedsYou || it.QKind != factory.QKindGitHubAccess {
			t.Fatalf("refusal: %d refreshes=%d held=%v state=%s question=%s", w.Code, g.refreshes, held, it.State, it.QKind)
		}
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
	if err := keys.Put("former", "github", "legacy-copy", "sign-in", rg.now); err != nil {
		t.Fatal(err)
	}
	if err := keys.Put("personal", "github", "own-key", "own", rg.now); err != nil {
		t.Fatal(err)
	}
	access, err := rg.h.runnerGitHubAccess()
	if err != nil || access["former"] || !access["personal"] {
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
	o.h.workers.wait = time.Second
	a := o.attachServerRunner(t, testRunnerToken, 201)
	job := o.add(t, "abir")
	if err := o.st.Update(job.ID, func(it *factory.Item) error {
		it.Origin, it.Author, it.Num, it.Tier = factory.OriginForge, "visitor", 17, ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	resolved := make(chan struct{}, 1)
	reader := http.Client{Transport: githubTransport(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		select {
		case resolved <- struct{}{}:
		default:
		}
		return nil, io.ErrUnexpectedEOF
	})}
	o.st.SetTierResolver(func(ctx context.Context, it factory.Item) (factory.Tier, time.Time, error) {
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/user", nil)
		_, err := reader.Do(req)
		return "", time.Time{}, err
	})
	var pull api.WorkerPull
	o.request(t, "GET", "/v1/workers/pull", a.Credential, nil, 200, &pull)
	if !api.ToItem(pull.Job).RefusesWrite() {
		t.Fatal("worker received write permission for an unknown author")
	}
	if calls.Load() != 0 {
		t.Fatal("pull contacted GitHub")
	}
	if it, err := o.st.GetSaved(job.ID); err != nil || !it.RefusesWrite() {
		t.Fatal("unknown author permitted")
	}
	select {
	case <-resolved:
	case <-time.After(5 * time.Second):
		t.Fatal("background pass did not look up the author")
	}
}
