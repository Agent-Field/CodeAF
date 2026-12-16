package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	lanes "github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/provider/modelapi"
)

const (
	testRunnerToken = "cfs_runner-test-token-000000000000"
	testSweafToken  = "cfs_sweaf-test-token-0000000000000"
	testPrafToken   = "cfs_praf-test-token-00000000000000"
	testFactoryKey  = "sk-test-factory-0001"
)

// factoryRig is an organization server with the Factory's model door on. Each
// call is answered by script: what the provider billed for it.
type factoryRig struct {
	*wsOrg
	mu    sync.Mutex
	cost  float64
	calls int
	keys  []string
	// gate, when set, holds every answered call until it is closed; started
	// hears each call that reached the provider.
	gate    chan struct{}
	started chan struct{}
}

func newFactoryRig(t *testing.T) *factoryRig {
	t.Helper()
	rg := &factoryRig{wsOrg: newWSOrg(t), cost: 0.01}
	rg.cfg.FactoryMeter = &FactoryMeterConfig{
		UpstreamKey: testFactoryKey,
		Services:    map[string]string{FactoryRunner: testRunnerToken, "swe-af": testSweafToken, "pr-af": testPrafToken},
		// $0.0001 a token out and nothing in: a call's quote is its max_tokens
		// times $0.0001.
		ModelPrice: func(string) (float64, float64, bool) { return 0, 0.0001, true },
		CompleterFor: func(_ string, key string) func(string) modelapi.Completer {
			return func(model string) modelapi.Completer {
				return hostedModelCompleter(func(ctx context.Context, _ []ai.Message, _ ...ai.Option) (*ai.Response, error) {
					rg.mu.Lock()
					rg.calls++
					rg.keys = append(rg.keys, key)
					cost, gate, started := rg.cost, rg.gate, rg.started
					rg.mu.Unlock()
					if started != nil {
						started <- struct{}{}
					}
					if gate != nil {
						<-gate
					}
					return meteredAnswer(ctx, model, "ok", cost), nil
				})
			}
		},
	}
	restartAccessOrg(t, rg.wsOrg)
	t.Cleanup(rg.h.closeFactoryModels)
	return rg
}

func (rg *factoryRig) send(bearerToken, method, target string, body any) *httptest.ResponseRecorder {
	text := ""
	switch b := body.(type) {
	case nil:
	case string:
		text = b
	default:
		data, _ := json.Marshal(b)
		text = string(data)
	}
	r := httptest.NewRequest(method, target, strings.NewReader(text))
	r.RemoteAddr = "192.0.2.9:1234"
	if bearerToken != "" {
		r.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	w := httptest.NewRecorder()
	rg.h.ServeHTTP(w, r)
	return w
}

func (rg *factoryRig) grant(t *testing.T, g api.FactoryModelGrant) api.FactoryModelAccess {
	t.Helper()
	w := rg.send(testRunnerToken, http.MethodPost, api.FactoryModelAccessPath, g)
	if w.Code != http.StatusOK {
		t.Fatalf("grant = %d %s", w.Code, w.Body)
	}
	var access api.FactoryModelAccess
	if err := json.Unmarshal(w.Body.Bytes(), &access); err != nil {
		t.Fatal(err)
	}
	return access
}

func (rg *factoryRig) call(token string, maxTokens int) *httptest.ResponseRecorder {
	body := `{"model":"deepseek/deepseek-v4.1-flash","messages":[{"role":"user","content":"Hi"}],"max_tokens":` +
		itoa(maxTokens) + `}`
	return rg.send(token, http.MethodPost, modelapi.ChatURL(api.FactoryModelPath), body)
}

func (rg *factoryRig) upstreamCalls() int {
	rg.mu.Lock()
	defer rg.mu.Unlock()
	return rg.calls
}

// A job's model call goes through the door with the job's own access, is
// answered on the organization's key (which the caller never sees), and lands
// in the Factory ledger with everything that attributes it, at the provider's
// billed cost with the door's quote beside it, and NOT in the chat spend table.
func TestFactoryJobCallIsMeteredIntoTheFactoryLedgerOnly(t *testing.T) {
	rg := newFactoryRig(t)
	access := rg.grant(t, api.FactoryModelGrant{Job: 12, Step: "build", Role: "worker", Repo: "acme/api",
		StartedBy: "abir", Team: "Platform", Services: []string{"swe-af"}, BudgetUSD: 1})
	if !strings.HasPrefix(access.Token, "cfj_") || access.ModelURL == "" {
		t.Fatalf("access = %+v", access)
	}
	if w := rg.call(access.Token, 100); w.Code != http.StatusOK {
		t.Fatalf("job call = %d %s", w.Code, w.Body)
	}
	if rg.keys[0] != testFactoryKey {
		t.Fatalf("the upstream was called with %q, want the organization's Factory key", rg.keys[0])
	}
	calls, err := rg.st.FactoryJobCalls(12)
	if err != nil || len(calls) != 1 {
		t.Fatalf("ledger = %+v, %v", calls, err)
	}
	c := calls[0]
	if c.Step != "build" || c.Role != "worker" || c.Repo != "acme/api" || c.StartedBy != "abir" || c.Team != "Platform" ||
		c.Model == "" || c.CostUSD != 0.01 || c.QuoteUSD != 0.01 || c.Service != "swe-af" {
		t.Fatalf("ledger row = %+v", c)
	}
	if by, _ := rg.st.WorkstreamSpendSince("2000-01-01T00:00:00Z"); len(by) != 0 {
		t.Fatalf("a Factory call reached the chat spend table: %v", by)
	}
}

// SWE-AF and PR-AF hold a service access, never a provider key, and cannot
// carry a job's own access. Their calls are attributed to the one live grant
// that names their service.
func TestServiceCallIsAttributedToItsServicesLiveJob(t *testing.T) {
	rg := newFactoryRig(t)
	rg.grant(t, api.FactoryModelGrant{Job: 3, Step: "review", Role: "checker", Repo: "acme/web", StartedBy: "mia", Services: []string{"pr-af"}})
	rg.grant(t, api.FactoryModelGrant{Job: 4, Step: "build", Role: "worker", Repo: "acme/api", StartedBy: "abir", Services: []string{"swe-af"}})
	if w := rg.call(testPrafToken, 10); w.Code != http.StatusOK {
		t.Fatalf("pr-af call = %d %s", w.Code, w.Body)
	}
	calls, _ := rg.st.FactoryJobCalls(3)
	if len(calls) != 1 || calls[0].Service != "pr-af" || calls[0].Role != "checker" || calls[0].StartedBy != "mia" {
		t.Fatalf("job 3's calls = %+v", calls)
	}
	// A service may not open access for a job: only the runner registers grants.
	if w := rg.send(testSweafToken, http.MethodPost, api.FactoryModelAccessPath, api.FactoryModelGrant{Job: 9}); w.Code != http.StatusForbidden {
		t.Fatalf("swe-af registering a grant = %d %s", w.Code, w.Body)
	}
	if w := rg.call("cfj_never-issued", 10); w.Code != http.StatusUnauthorized {
		t.Fatalf("an unknown access = %d %s", w.Code, w.Body)
	}
	if w := rg.call(testFactoryKey, 10); w.Code != http.StatusUnauthorized {
		t.Fatalf("the provider key itself = %d %s", w.Code, w.Body)
	}
}

// A SERVICE ACCESS CARRIES EVERY LIVE JOB'S PLACES. SWE-AF sends all its
// builds' calls on its one service access, so the door's in-flight bound is
// one job's places for each live job naming the service, not one job's places
// for the whole fleet: a stress run with dozens of builds moved no faster than
// eight calls at once. A job's own access keeps one job's places.
func TestAServiceAccessHasEveryLiveJobsPlacesInFlight(t *testing.T) {
	rg := newFactoryRig(t)
	const jobs = 3
	for j := 1; j <= jobs; j++ {
		rg.grant(t, api.FactoryModelGrant{Job: 40 + j, Step: "build", Role: "worker", Repo: "acme/api", StartedBy: "abir",
			Services: []string{"swe-af"}, BudgetUSD: 5})
	}
	own := rg.grant(t, api.FactoryModelGrant{Job: 60, Step: "build", Role: "worker", Repo: "acme/web", StartedBy: "mia", BudgetUSD: 5})
	places := factoryModelInFlight * jobs
	rg.gate, rg.started = make(chan struct{}), make(chan struct{}, places+factoryModelInFlight+2)
	codes := make(chan int, places+factoryModelInFlight+2)
	for range places {
		go func() { codes <- rg.call(testSweafToken, 10).Code }()
	}
	for range places {
		select {
		case <-rg.started:
		case <-time.After(5 * time.Second):
			close(rg.gate)
			t.Fatalf("only some of the service's %d places reached the provider", places)
		}
	}
	if w := rg.call(testSweafToken, 10); w.Code != http.StatusTooManyRequests {
		t.Errorf("a service call past every live job's places = %d %s, want 429", w.Code, w.Body)
	}
	for range factoryModelInFlight {
		go func() { codes <- rg.call(own.Token, 10).Code }()
	}
	for range factoryModelInFlight {
		select {
		case <-rg.started:
		case <-time.After(5 * time.Second):
			close(rg.gate)
			t.Fatal("a job's own access did not get its places while the service's were full")
		}
	}
	if w := rg.call(own.Token, 10); w.Code != http.StatusTooManyRequests {
		t.Errorf("a job's own call past its places = %d %s, want 429", w.Code, w.Body)
	}
	close(rg.gate)
	for range places + factoryModelInFlight {
		if code := <-codes; code != http.StatusOK {
			t.Errorf("an admitted call = %d", code)
		}
	}
}

// A SERVICE'S SERVER TAKES EACH CALL'S ROOM. The calls of a service access
// that stands for several live builds are no one job's, so they leave every
// job's budget where it was, and the server that carries them stays open while
// any one is in flight. Kept at the room it opened with, its ceiling refused
// every later call once the fleet had spent that much between them, and the
// refusal paused every live build at a budget none of them had reached.
func TestASharedServiceServerTakesEachCallsRoom(t *testing.T) {
	rg := newFactoryRig(t)
	for j := 1; j <= 2; j++ {
		rg.grant(t, api.FactoryModelGrant{Job: 70 + j, Step: "build", Role: "worker", Repo: "acme/api", StartedBy: "abir",
			Services: []string{"swe-af"}, BudgetUSD: 0.05})
	}
	gate := make(chan struct{})
	rg.mu.Lock()
	rg.gate, rg.started = gate, make(chan struct{}, 1)
	rg.mu.Unlock()
	held := make(chan int, 1)
	go func() { held <- rg.call(testSweafToken, 10).Code }()
	select {
	case <-rg.started:
	case <-time.After(5 * time.Second):
		close(gate)
		t.Fatal("the call that keeps the server open never reached the provider")
	}
	rg.mu.Lock()
	rg.gate, rg.started = nil, nil
	rg.mu.Unlock()
	// Each answer costs the rig's $0.01: eight of them pass the $0.05 room the
	// server opened with, while each job's own room stays $0.05.
	for i := range 8 {
		if w := rg.call(testSweafToken, 10); w.Code != http.StatusOK {
			close(gate)
			t.Fatalf("service call %d while its server stayed open = %d %s, want 200", i+1, w.Code, w.Body)
		}
	}
	close(gate)
	if code := <-held; code != http.StatusOK {
		t.Errorf("the call that kept the server open = %d", code)
	}
	for _, job := range []int{71, 72} {
		if spent, _ := rg.st.FactoryJobSpend(job); spent.USD != 0 {
			t.Errorf("job %d was booked $%.2f for calls that were no one job's", job, spent.USD)
		}
	}
}

// THE BUDGET ACTS BEFORE THE SPEND. A call whose quote would pass what is left
// of the job's budget is refused with a sentence and never reaches the
// provider; the grant says it is capped so the runner can pause the job and ask
// the person who started it; raising the budget opens it again.
func TestAJobAtItsBudgetIsRefusedBeforeTheCall(t *testing.T) {
	rg := newFactoryRig(t)
	rg.cost = 0.09
	access := rg.grant(t, api.FactoryModelGrant{Job: 21, Step: "build", Repo: "acme/api", StartedBy: "abir", BudgetUSD: 0.10})
	if w := rg.call(access.Token, 100); w.Code != http.StatusOK { // quoted $0.01, billed $0.09
		t.Fatalf("first call = %d %s", w.Code, w.Body)
	}
	w := rg.call(access.Token, 200) // quoted $0.02, $0.01 left
	if w.Code != http.StatusPaymentRequired || !strings.Contains(w.Body.String(), "budget of $0.10") || rg.upstreamCalls() != 1 {
		t.Fatalf("over-budget call = %d %s; upstream %d", w.Code, w.Body, rg.upstreamCalls())
	}
	var state api.FactoryModelGrantState
	r := rg.send(testRunnerToken, http.MethodGet, api.FactoryModelAccessPath+"/21", nil)
	if err := json.Unmarshal(r.Body.Bytes(), &state); err != nil || state.State != api.FactoryGrantCapped ||
		!strings.Contains(state.Words, "@abir") || state.SpentUSD != 0.09 || state.NodeSpentUSD != 0 {
		t.Fatalf("grant state = %d %s", r.Code, r.Body)
	}
	rg.grant(t, api.FactoryModelGrant{Job: 21, Step: "build", Repo: "acme/api", StartedBy: "abir", BudgetUSD: 1})
	if w := rg.call(access.Token, 200); w.Code != http.StatusOK {
		t.Fatalf("after the budget was raised = %d %s", w.Code, w.Body)
	}
}

// A repo's monthly cap in the organization's policy stops every job on it.
func TestARepoAtItsMonthlyCapIsRefused(t *testing.T) {
	rg := newFactoryRig(t)
	policy, _ := rg.st.OrgPolicy()
	policy.Factory.RepoMonthlyCapUSD = map[string]float64{"acme/api": 0.005}
	if _, err := rg.st.SavePolicy(policy, policy.Rev); err != nil {
		t.Fatal(err)
	}
	access := rg.grant(t, api.FactoryModelGrant{Job: 30, Repo: "acme/api", StartedBy: "abir"})
	w := rg.call(access.Token, 100)
	if w.Code != http.StatusPaymentRequired || !strings.Contains(w.Body.String(), "acme/api") || rg.upstreamCalls() != 0 {
		t.Fatalf("call past the repo cap = %d %s; upstream %d", w.Code, w.Body, rg.upstreamCalls())
	}
}

// THE $0.00027 AGAINST $0.56 BUG. A call is booked at what the provider billed,
// never at the door's estimate, and one that cost more than its quote is
// flagged. Before the door, a job's own view counted only the factory's small
// calls and none of SWE-AF's, so a $0.56 run read $0.00027.
func TestTheLedgerKeepsTheBilledCostAndFlagsAnOverQuote(t *testing.T) {
	rg := newFactoryRig(t)
	rg.cost = 0.56
	rg.grant(t, api.FactoryModelGrant{Job: 40, Repo: "acme/api", StartedBy: "abir", Services: []string{"swe-af"}})
	if w := rg.call(testSweafToken, 3); w.Code != http.StatusOK { // quoted $0.0003
		t.Fatalf("call = %d %s", w.Code, w.Body)
	}
	var state api.FactoryModelGrantState
	r := rg.send(testRunnerToken, http.MethodGet, api.FactoryModelAccessPath+"/40", nil)
	if err := json.Unmarshal(r.Body.Bytes(), &state); err != nil || state.NodeSpentUSD != 0.56 {
		t.Fatalf("grant state = %d %s, want the node's $0.56", r.Code, r.Body)
	}
	job, _ := rg.st.FactoryJobSpend(40)
	if job.USD != 0.56 || job.OverQuote != 1 {
		t.Fatalf("job 40 = %+v, want the billed $0.56, flagged over its quote", job)
	}
}

// Members see the Factory spend of the jobs they started; the operator sees all.
func TestFactorySpendReadsKeepMembersToTheirOwnJobs(t *testing.T) {
	rg := newFactoryRig(t)
	a := rg.grant(t, api.FactoryModelGrant{Job: 1, Repo: "acme/api", StartedBy: "abir", Team: "Platform"})
	m := rg.grant(t, api.FactoryModelGrant{Job: 2, Repo: "acme/web", StartedBy: "mia", Team: "Growth"})
	rg.call(a.Token, 100)
	rg.call(m.Token, 100)
	rg.call(m.Token, 100)

	var mine api.FactorySpend
	w := rg.send(rg.tokens["abir"], http.MethodGet, api.FactorySpendPath+"?by=job&window=month", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &mine); err != nil || w.Code != http.StatusOK || len(mine.Rows) != 1 || mine.Rows[0].Key != "1" {
		t.Fatalf("abir's spend = %d %s", w.Code, w.Body)
	}
	var all api.FactorySpend
	w = rg.send(rg.tokens["owner"], http.MethodGet, api.FactorySpendPath+"?by=person&window=30d", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil || len(all.Rows) != 2 || all.Rows[0].Key != "mia" || all.Rows[0].USD != 0.02 {
		t.Fatalf("operator's spend = %d %s", w.Code, w.Body)
	}
	if w := rg.send(rg.tokens["abir"], http.MethodGet, api.FactorySpendPath+"/jobs/2", nil); w.Code != http.StatusNotFound {
		t.Fatalf("abir reading mia's job = %d %s", w.Code, w.Body)
	}
	var job api.FactoryJobSpend
	w = rg.send(rg.tokens["mia"], http.MethodGet, api.FactorySpendPath+"/jobs/2", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil || len(job.Calls) != 2 || job.QuoteUSD != 0.02 || job.USD != 0.02 {
		t.Fatalf("mia's job = %d %s", w.Code, w.Body)
	}
	var top api.FactoryTopSpend
	w = rg.send(rg.tokens["owner"], http.MethodGet, api.FactorySpendPath+"/top?window=month", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &top); err != nil || len(top.People) != 2 || top.People[0].Key != "mia" || len(top.Repos) != 2 {
		t.Fatalf("top = %d %s", w.Code, w.Body)
	}
	_ = provider.Billed{}
}

// TWO JOBS IN FLIGHT SHARE ONE CAP. A call still out holds its quote against
// every limit it counts toward, so a second job's call in the same repo is
// quoted against what the first left, not against the whole cap.
func TestTwoJobsInFlightCannotTogetherPassTheirRepoCap(t *testing.T) {
	rg := newFactoryRig(t)
	policy, _ := rg.st.OrgPolicy()
	policy.Factory.RepoMonthlyCapUSD = map[string]float64{"acme/api": 0.015}
	if _, err := rg.st.SavePolicy(policy, policy.Rev); err != nil {
		t.Fatal(err)
	}
	rg.gate, rg.started = make(chan struct{}), make(chan struct{}, 4)
	a := rg.grant(t, api.FactoryModelGrant{Job: 50, Repo: "acme/api", StartedBy: "abir"})
	b := rg.grant(t, api.FactoryModelGrant{Job: 51, Repo: "acme/api", StartedBy: "mia"})
	first := make(chan int, 1)
	go func() { first <- rg.call(a.Token, 100).Code }() // quoted $0.01
	<-rg.started
	second := make(chan *httptest.ResponseRecorder, 1)
	go func() { second <- rg.call(b.Token, 100) }() // quoted $0.01, $0.005 left
	select {
	case w := <-second:
		if w.Code != http.StatusPaymentRequired || !strings.Contains(w.Body.String(), "acme/api") {
			t.Errorf("second job's call = %d %s", w.Code, w.Body)
		}
	case <-time.After(5 * time.Second):
		t.Error("the second job's call was let through while the first held the repo's room")
	}
	close(rg.gate)
	if code := <-first; code != http.StatusOK {
		t.Fatalf("first job's call = %d", code)
	}
}

// A job whose starter is not known still says who can act, without a broken
// handle.
func TestAJobWithNoStarterIsRefusedInPlainWords(t *testing.T) {
	rg := newFactoryRig(t)
	access := rg.grant(t, api.FactoryModelGrant{Job: 60, BudgetUSD: 0.001})
	w := rg.call(access.Token, 100)
	if w.Code != http.StatusPaymentRequired || strings.Contains(w.Body.String(), "@the") || !strings.Contains(w.Body.String(), "budget of $0.00") {
		t.Fatalf("refusal = %d %s", w.Code, w.Body)
	}
}

// An organization admin who is not the operator also sees every job's spend.
func TestAnAdminReadsEveryonesFactorySpend(t *testing.T) {
	rg := newFactoryRig(t)
	if _, err := rg.st.SetPersonRole("abir", "admin", "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	m := rg.grant(t, api.FactoryModelGrant{Job: 2, Repo: "acme/web", StartedBy: "mia"})
	rg.call(m.Token, 100)
	var all api.FactorySpend
	w := rg.send(rg.tokens["abir"], http.MethodGet, api.FactorySpendPath+"?by=person", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil || all.Scope != "all" || len(all.Rows) != 1 || all.Rows[0].Key != "mia" {
		t.Fatalf("admin's spend = %d %s", w.Code, w.Body)
	}
}

// A NAMED ADMINISTRATOR'S FACTORY SPEND NAMES ONLY THE REPOSITORIES THEY COULD
// OPEN. Being named an administrator is reading what everyone spent, not a
// way to learn which repositories exist: the report by repository says of a
// job they cannot see only what it spent, in one unnamed line, and the month's
// ledger names a project or chat only when they could open it. The Factory
// ledger named every repository to them, by repository, among the biggest
// spenders and on each job's page. It now follows the same rule. The
// operator's answers are as they were, and so are every total, the people and
// the teams.
func TestANamedAdministratorsFactorySpendNamesOnlyRepositoriesTheyCouldOpen(t *testing.T) {
	rg := newFactoryRig(t)
	if _, err := rg.st.SetPersonRole("abir", "admin", "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	// acme/web is the organization's, so every member reads it. No other
	// repository is anybody's to read with their own GitHub sign-in.
	if err := rg.st.SetRepos([]string{"acme/web"}); err != nil {
		t.Fatal(err)
	}
	rg.h.config.GitHubHTTPClient = (&fakeGitHub{t: t, repoStatus: http.StatusNotFound}).client()
	for _, job := range []struct {
		grant api.FactoryModelGrant
		calls int
	}{
		{api.FactoryModelGrant{Job: 1, Repo: "acme/web", StartedBy: "mia", Team: "Growth"}, 1},
		{api.FactoryModelGrant{Job: 2, Repo: "acme/payroll", StartedBy: "mia", Team: "Growth"}, 2},
		{api.FactoryModelGrant{Job: 3, Repo: "acme/secret", StartedBy: "santosh", Team: "Platform"}, 3},
		// The administrator's own job: their own row says everything.
		{api.FactoryModelGrant{Job: 4, Repo: "acme/ledger", StartedBy: "abir", Team: "Platform"}, 1},
	} {
		access := rg.grant(t, job.grant)
		for range job.calls {
			if w := rg.call(access.Token, 100); w.Code != http.StatusOK {
				t.Fatalf("job %d's call = %d %s", job.grant.Job, w.Code, w.Body)
			}
		}
	}
	read := func(who, path string, out any) string {
		t.Helper()
		w := rg.send(rg.tokens[who], http.MethodGet, api.FactorySpendPath+path, nil)
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("%s reading %s = %d %s", who, path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	keys := func(rows []api.FactorySpendRow) []string {
		out := []string{}
		for _, row := range rows {
			out = append(out, row.Key)
		}
		return out
	}
	cents := func(usd float64) int { return int(usd*100 + 0.5) }

	// The operator's view is as it was: every repository by name.
	var whole api.FactorySpend
	read("owner", "?by=repo", &whole)
	if got := keys(whole.Rows); !reflect.DeepEqual(got, []string{"acme/secret", "acme/payroll", "acme/ledger", "acme/web"}) || cents(whole.USD) != 7 {
		t.Fatalf("the operator's spend by repository = %v totalling %g", got, whole.USD)
	}
	var wholeJob api.FactoryJobSpend
	if read("owner", "/jobs/2", &wholeJob); wholeJob.Repo != "acme/payroll" {
		t.Fatalf("the operator's job page names %q, want its repository", wholeJob.Repo)
	}

	// The administrator: the same total, the repositories they could open by
	// name, and everything else as one unnamed row.
	var theirs api.FactorySpend
	body := read("abir", "?by=repo", &theirs)
	if strings.Contains(body, "payroll") || strings.Contains(body, "secret") {
		t.Fatalf("the administrator's spend by repository names a repository they could not open: %s", body)
	}
	if got := keys(theirs.Rows); theirs.Scope != "all" || !reflect.DeepEqual(got, []string{"", "acme/ledger", "acme/web"}) || cents(theirs.USD) != cents(whole.USD) {
		t.Fatalf("the administrator's spend by repository = %v totalling %g with scope %q", got, theirs.USD, theirs.Scope)
	}
	if rest := theirs.Rows[0]; cents(rest.USD) != 5 || rest.Calls != 5 {
		t.Fatalf("the unnamed row = %+v, want the $0.05 and 5 calls of the two repositories", rest)
	}
	var top api.FactoryTopSpend
	body = read("abir", "/top", &top)
	if strings.Contains(body, "payroll") || strings.Contains(body, "secret") {
		t.Fatalf("the administrator's biggest spenders name a repository they could not open: %s", body)
	}
	if got := keys(top.Repos); !reflect.DeepEqual(got, []string{"", "acme/ledger", "acme/web"}) {
		t.Fatalf("the administrator's biggest repositories = %v", got)
	}
	if got := keys(top.People); !reflect.DeepEqual(got, []string{"mia", "santosh", "abir"}) || len(top.Jobs) != 4 || len(top.Teams) != 2 {
		t.Fatalf("people, jobs and teams are the administrator's to read whole: %v, %d jobs, %d teams", got, len(top.Jobs), len(top.Teams))
	}
	// A job's page says who started it and what it cost, and its repository
	// only when they could open it.
	for job, repo := range map[int]string{1: "acme/web", 2: "", 3: "", 4: "acme/ledger"} {
		var page api.FactoryJobSpend
		body := read("abir", "/jobs/"+itoa(job), &page)
		if page.Repo != repo || page.StartedBy == "" || len(page.Calls) == 0 || strings.Contains(body, "payroll") || strings.Contains(body, "secret") {
			t.Fatalf("the administrator's page of job %d = %s, want repository %q", job, body, repo)
		}
	}
	// By person it is everyone's, as before.
	var people api.FactorySpend
	if read("abir", "?by=person", &people); !reflect.DeepEqual(keys(people.Rows), []string{"mia", "santosh", "abir"}) {
		t.Fatalf("the administrator's spend by person = %v", keys(people.Rows))
	}
	// A member's own jobs name their repository, readable to them or not.
	var mine api.FactorySpend
	if read("mia", "?by=repo", &mine); mine.Scope != "mine" || !reflect.DeepEqual(keys(mine.Rows), []string{"acme/payroll", "acme/web"}) {
		t.Fatalf("a member's own spend by repository = %v with scope %q", keys(mine.Rows), mine.Scope)
	}
}

func TestFactoryModelDoorPassesPatientRateLimits(t *testing.T) {
	rg := newFactoryRig(t)
	var gotRole lanes.Role
	var gotPatient bool
	inner := rg.cfg.FactoryMeter.CompleterFor
	rg.cfg.FactoryMeter.CompleterFor = func(upstream, key string) func(string) modelapi.Completer {
		base := inner(upstream, key)
		return func(model string) modelapi.Completer {
			c := base(model)
			return hostedModelCompleter(func(ctx context.Context, messages []ai.Message, opts ...ai.Option) (*ai.Response, error) {
				gotRole = provider.RoleFrom(ctx)
				gotPatient = provider.PatientRateLimits(ctx)
				return c.CompleteWithMessages(ctx, messages, opts...)
			})
		}
	}
	restartAccessOrg(t, rg.wsOrg)

	access := rg.grant(t, api.FactoryModelGrant{Job: 99, Step: "build", Role: "worker", Repo: "acme/api",
		StartedBy: "abir", Team: "Platform", Services: []string{"swe-af"}, BudgetUSD: 1})
	if w := rg.call(access.Token, 100); w.Code != http.StatusOK {
		t.Fatalf("call = %d %s", w.Code, w.Body)
	}
	if gotRole != lanes.RoleLeafUnattended {
		t.Fatalf("factory model door role = %q, want %q", gotRole, lanes.RoleLeafUnattended)
	}
	if !gotPatient {
		t.Fatal("factory model door must pass WithPatientRateLimits for RoleLeafUnattended")
	}
}
