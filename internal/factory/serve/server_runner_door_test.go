package serve

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

// doorRig is an organization whose server runner holds one of abir's jobs,
// with a fake git host and GitHub API behind the job's doors.
type doorRig struct {
	*wsOrg
	host string
	held int

	mu   sync.Mutex
	seen []string
	// graphql is each GraphQL body GitHub was sent, in order.
	graphql []string
	// hang makes the git host answer nothing until the call is given up.
	hang bool
}

// doorNodes are the GraphQL nodes the fake GitHub knows: a node id's type
// and the repository it is in.
var doorNodes = map[string][2]string{
	"PR_api":        {"PullRequest", "acme/api"},
	"PR_secret":     {"PullRequest", "acme/secret"},
	"THREAD_api":    {"PullRequestReviewThread", "Acme/API"},
	"THREAD_secret": {"PullRequestReviewThread", "acme/secret"},
	"ISSUE_api":     {"Issue", "acme/api"},
}

func newDoorRig(t *testing.T) *doorRig {
	t.Helper()
	d := &doorRig{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pass, basic := r.BasicAuth()
		if !basic {
			pass = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		d.mu.Lock()
		d.seen = append(d.seen, r.Method+" "+r.URL.RequestURI()+" "+pass)
		hang := d.hang
		d.mu.Unlock()
		if hang {
			<-r.Context().Done()
			return
		}
		if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/merge") {
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["merge_method"] != "squash" {
				http.Error(w, "missing merge method", http.StatusUnprocessableEntity)
				return
			}
			// Echo the head so the caller can check what crossed the proxy.
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": body["sha"], "merged": true})
			return
		}
		if r.URL.Path == "/graphql" {
			body, _ := io.ReadAll(r.Body)
			d.mu.Lock()
			d.graphql = append(d.graphql, string(body))
			d.mu.Unlock()
			var q struct {
				Query     string
				Variables map[string]any
			}
			_ = json.Unmarshal(body, &q)
			if strings.Contains(q.Query, "nameWithOwner") {
				id, _ := q.Variables["id"].(string)
				node, ok := doorNodes[id]
				if !ok {
					_, _ = io.WriteString(w, `{"data":{"node":null}}`)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"node": map[string]any{
					"__typename": node[0], "repository": map[string]any{"nameWithOwner": node[1]}}}})
				return
			}
		}
		if r.URL.Path == "/acme/api.git/git-receive-pack" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, "{}")
	}))
	t.Cleanup(up.Close)
	previous, previousAPI := runnerGitHostsHook, runnerGitHubAPIHook
	runnerGitHostsHook, runnerGitHubAPIHook = []string{up.URL}, up.URL
	t.Cleanup(func() { runnerGitHostsHook, runnerGitHubAPIHook = previous, previousAPI })
	d.wsOrg = newServerRunnerOrg(t)
	memberGitHub(t, map[string]string{"abir": "gh-abir"})
	attached := d.attachServerRunner(t, testRunnerToken, http.StatusCreated)
	d.held = d.add(t, "abir").ID
	var pulled api.WorkerPull
	d.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 200, &pulled)
	if pulled.Lease.Job != d.held {
		t.Fatalf("the server runner's lease = %+v", pulled.Lease)
	}
	d.host = strings.TrimPrefix(up.URL, "http://")
	return d
}

// call sends one request through a job's door with password as the Basic
// password, answering the status.
func (d *doorRig) call(method, target, password string) int {
	r := httptest.NewRequest(method, target, strings.NewReader(""))
	r.RemoteAddr = "192.0.2.9:1234"
	if password != "" {
		r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+password)))
	}
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	return w.Code
}

// post sends body through a job's door with password as the Basic password,
// answering the status.
func (d *doorRig) post(target, password, body string) int {
	r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.9:1234"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+password)))
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	return w.Code
}

func (d *doorRig) gitURL(job int, repo, rest string) string {
	return api.FactoryGitPath + strconv.Itoa(job) + "/" + d.host + "/" + repo + ".git/" + rest
}

func (d *doorRig) upstream() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.seen...)
}

// jobAccess registers the held job's model grant for swe-af and answers what
// the runner hands the step's node: the job's model access (cfj_…) and its git
// access (cfg_…).
func (d *doorRig) jobAccess(t *testing.T, job int) api.FactoryModelAccess {
	t.Helper()
	data, _ := json.Marshal(api.FactoryModelGrant{Job: job, Repo: "acme/api", StartedBy: "abir", Services: []string{"swe-af", FactoryRunner}})
	r := httptest.NewRequest(http.MethodPost, api.FactoryModelAccessPath, strings.NewReader(string(data)))
	r.RemoteAddr = "192.0.2.9:1234"
	r.Header.Set("Authorization", "Bearer "+testRunnerToken)
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	var access api.FactoryModelAccess
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &access) != nil || access.Token == "" {
		t.Fatalf("grant = %d %s", w.Code, w.Body)
	}
	return access
}

// EVERY CALL THROUGH A JOB'S GIT DOOR IS RECORDED: the job, its starter, the
// repository, what kind of call it was, how it ended and when. An admin reads
// every record, the starter their own jobs', and anyone else none.
func TestTheJobGitDoorKeepsAnAuditOfEachCallForAdminsAndTheStarter(t *testing.T) {
	d := newDoorRig(t)
	if code := d.call("GET", d.gitURL(d.held, "acme/api", "info/refs?service=git-upload-pack"), testRunnerToken); code != 200 {
		t.Fatalf("fetch = %d", code)
	}
	if code := d.call("POST", d.gitURL(d.held, "acme/api", "git-receive-pack"), testRunnerToken); code != http.StatusForbidden {
		t.Fatalf("a push the host refused = %d", code)
	}
	if code := d.call("GET", d.gitURL(d.held, "acme/secret", "info/refs?service=git-upload-pack"), testRunnerToken); code != http.StatusForbidden {
		t.Fatalf("another repository = %d", code)
	}

	var all api.FactoryGitCalls
	d.do(t, "owner", "GET", api.FactoryGitAuditPath, -1, nil, 200, &all)
	if len(all.Calls) != 3 {
		t.Fatalf("the admin reads %d calls: %+v", len(all.Calls), all.Calls)
	}
	first, push, refused := all.Calls[0], all.Calls[1], all.Calls[2]
	if first.Job != d.held || first.StartedBy != "abir" || first.Repo != "acme/api" || first.Door != api.FactoryDoorGit ||
		first.Method != "GET" || first.Class != "fetch" || first.Status != 200 || first.By != FactoryRunner || first.At == "" {
		t.Fatalf("the fetch's record = %+v", first)
	}
	if push.Class != "push" || push.Status != http.StatusForbidden {
		t.Fatalf("the refused push's record = %+v", push)
	}
	if refused.Repo != "acme/secret" || refused.Status != http.StatusForbidden {
		t.Fatalf("the other repository's record = %+v", refused)
	}

	var own api.FactoryGitCalls
	d.do(t, "abir", "GET", api.FactoryGitAuditPath+"?job="+strconv.Itoa(d.held), -1, nil, 200, &own)
	if len(own.Calls) != 3 {
		t.Fatalf("the starter reads %d of their job's calls", len(own.Calls))
	}
	var none api.FactoryGitCalls
	d.do(t, "mia", "GET", api.FactoryGitAuditPath, -1, nil, 200, &none)
	if len(none.Calls) != 0 {
		t.Fatalf("someone else reads %+v", none.Calls)
	}
}

// THE JOB'S OWN GIT ACCESS OPENS THAT JOB'S DOOR, the step's node's way in:
// another job's door stays shut to it, the job's model access opens no door,
// and the git access makes no model call.
func TestAJobsOwnGitAccessOpensItsOwnDoorOnly(t *testing.T) {
	d := newDoorRig(t)
	grant := d.jobAccess(t, d.held)
	access := grant.GitToken
	if !strings.HasPrefix(access, "cfg_") {
		t.Fatalf("the grant's git access = %q", access)
	}
	if code := d.call("GET", d.gitURL(d.held, "acme/api", "info/refs?service=git-upload-pack"), grant.Token); code != http.StatusUnauthorized {
		t.Fatalf("the job's model access at its git door = %d", code)
	}
	model := httptest.NewRequest(http.MethodPost, api.FactoryModelPath+"/chat/completions", strings.NewReader(`{}`))
	model.Header.Set("Authorization", "Bearer "+access)
	mw := httptest.NewRecorder()
	d.h.ServeHTTP(mw, model)
	if mw.Code != http.StatusUnauthorized {
		t.Fatalf("the job's git access at the model door = %d", mw.Code)
	}
	if code := d.call("GET", d.gitURL(d.held, "acme/api", "info/refs?service=git-upload-pack"), access); code != 200 {
		t.Fatalf("the job's own access = %d", code)
	}
	if seen := d.upstream(); len(seen) != 1 || !strings.HasSuffix(seen[0], " gh-abir") {
		t.Fatalf("the git host saw %q, want abir's access", seen)
	}
	other := d.add(t, "abir").ID
	if code := d.call("GET", d.gitURL(other, "acme/api", "info/refs?service=git-upload-pack"), access); code != http.StatusUnauthorized {
		t.Fatalf("another job's door with this job's access = %d", code)
	}
	var all api.FactoryGitCalls
	d.do(t, "owner", "GET", api.FactoryGitAuditPath+"?job="+strconv.Itoa(d.held), -1, nil, 200, &all)
	if len(all.Calls) != 1 || all.Calls[0].By != "job" {
		t.Fatalf("the record of the node's call = %+v", all.Calls)
	}
}

// THE JOB'S GITHUB API DOOR answers user and the job's own repository with
// the starter's access, and refuses GraphQL, other repositories and deletes
// before they reach GitHub.
func TestTheJobGitHubAPIDoorOpensUserAndTheJobsRepositoryOnly(t *testing.T) {
	d := newDoorRig(t)
	base := api.FactoryGitHubPath + strconv.Itoa(d.held)
	for _, ok := range []struct{ method, path string }{
		{"GET", "/user"},
		{"GET", "/repos/acme/api"},
		{"POST", "/repos/acme/api/pulls"},
		{"PATCH", "/repos/acme/api/pulls/12"},
		{"GET", "/repos/acme/api/commits/" + strings.Repeat("a", 40) + "/check-runs?per_page=100"},
	} {
		if code := d.call(ok.method, base+ok.path, testRunnerToken); code != 200 {
			t.Fatalf("%s %s = %d", ok.method, ok.path, code)
		}
	}
	for _, refused := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/repos/acme/secret/pulls", http.StatusForbidden},
		{"DELETE", "/repos/acme/api/git/refs/heads/main", http.StatusNotFound},
		{"GET", "/user/repos", http.StatusNotFound},
		{"PUT", "/repos/acme/api/collaborators/outsider", http.StatusNotFound},
		{"POST", "/repos/acme/api/transfer", http.StatusNotFound},
		{"PATCH", "/repos/acme/api", http.StatusNotFound},
		{"POST", "/repos/acme/api/hooks", http.StatusNotFound},
		{"POST", "/user", http.StatusNotFound},
	} {
		if code := d.call(refused.method, base+refused.path, testRunnerToken); code != refused.code {
			t.Fatalf("%s %s = %d, want %d", refused.method, refused.path, code, refused.code)
		}
	}
	seen := d.upstream()
	if len(seen) != 5 || seen[0] != "GET /user gh-abir" || seen[4] != "GET /repos/acme/api/commits/"+strings.Repeat("a", 40)+"/check-runs?per_page=100 gh-abir" {
		t.Fatalf("GitHub saw %q", seen)
	}
	var all api.FactoryGitCalls
	d.do(t, "abir", "GET", api.FactoryGitAuditPath, -1, nil, 200, &all)
	classes := []string{}
	for _, c := range all.Calls {
		classes = append(classes, c.Door+" "+c.Method+" "+c.Class+" "+strconv.Itoa(c.Status))
	}
	want := "api GET user 200|api GET repo 200|api POST pulls 200|api PATCH pulls/:n 200|api GET commits/:sha/check-runs 200|" +
		"api GET pulls 403|api DELETE refused 404|api GET refused 404|" +
		"api PUT refused 404|api POST refused 404|api PATCH refused 404|api POST refused 404|api POST refused 404"
	if strings.Join(classes, "|") != want {
		t.Fatalf("the starter reads %q\nwant %q", strings.Join(classes, "|"), want)
	}
}

func TestJobGitHubMergeRequiresTheServerRunnersReviewedLease(t *testing.T) {
	d := newDoorRig(t)
	put := func(job, number int, token, body string, want int) {
		t.Helper()
		target := fmt.Sprintf("%s%d/repos/acme/api/pulls/%d/merge", api.FactoryGitHubPath, job, number)
		req := httptest.NewRequest(http.MethodPut, target, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		d.h.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("merge job %d PR %d: %d %s, want %d", job, number, w.Code, w.Body.String(), want)
		}
	}
	body := `{"sha":"` + mergeTestHead + `","merge_method":"squash"}`
	put(d.held, 42, d.jobAccess(t, d.held).GitToken, body, 403)
	put(d.held, 42, testRunnerToken, body, 403)

	worker := attachOrgRunner(t, d.wsOrg, 2)
	held, err := d.st.Get(d.held)
	if err != nil {
		t.Fatal(err)
	}
	job := d.add(t, held.Person())
	if err := d.st.Update(job.ID, func(it *factory.Item) error {
		it.State, it.HeadCommit, it.Publish = factory.StateShipped, mergeTestHead, "pr"
		it.MergePolicy = &factory.MergePolicy{Method: "squash"}
		it.PullRequest = &factory.PullRequest{Number: 42, State: factory.PROpen, HeadSHA: mergeTestHead, BaseBranch: "main",
			Mergeable: factory.MergeableYes, ChecksRead: true, Checks: factory.PRChecks{Passed: 1}, ReviewsRead: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	job, err = d.st.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/v1/jobs/%d", job.ID)
	d.do(t, job.Person(), "POST", path+"/merge", -1, reviewedMerge(t, d.peopleV2Fixture, job), 200, nil)
	d.now = d.now.Add(factory.MergeUndo)
	d.do(t, job.Person(), "GET", path, -1, nil, 200, nil)
	var pull api.RunnerPull
	pullReviewedMerge(t, d.peopleV2Fixture, worker.Credential, &pull)
	if pull.Lease.Job != job.ID || len(pull.Signals) != 1 || pull.Signals[0].Words != mergeTestHead {
		t.Fatalf("wrong merge assignment: %+v", pull.Signals)
	}

	put(job.ID, 42, d.jobAccess(t, job.ID).GitToken, body, 403)
	put(job.ID, 43, testRunnerToken, body, 403)
	put(job.ID, 42, testRunnerToken, "{}", 403)
	put(job.ID, 42, testRunnerToken, `{"sha":"`+strings.Repeat("2", 40)+`"}`, 403)
	put(job.ID, 42, testRunnerToken, body+"{}", 403)
	put(job.ID, 42, testRunnerToken, strings.Replace(body, "squash", "rebase", 1), 403)
	if got := d.upstream(); len(got) != 0 {
		t.Errorf("unapproved merges reached GitHub: %v", got)
	}
	server := httptest.NewServer(d.h)
	t.Cleanup(server.Close)
	client := forge.NewClientAt(testRunnerToken, server.URL+api.FactoryGitHubPath+strconv.Itoa(job.ID))
	merged, err := client.MergePullRequest(t.Context(), "acme", "api", 42, mergeTestHead, "squash")
	if err != nil || merged.SHA != mergeTestHead {
		t.Fatalf("reviewed merge sent head %q: %v", merged.SHA, err)
	}
	if err := d.st.Update(job.ID, func(it *factory.Item) error {
		it.PullRequest.BaseBranch = "other"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	put(job.ID, 42, testRunnerToken, body, 403)
	if got := d.upstream(); len(got) != 1 || got[0] != "PUT /repos/acme/api/pulls/42/merge gh-"+job.Person() {
		t.Fatalf("GitHub should see only the reviewed merge: %v", got)
	}
}

// gql is a GraphQL request body.
func gql(query string, vars map[string]any) string {
	data, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	return string(data)
}

// THE GITHUB API DOOR OPENS THE FOUR GRAPHQL OPERATIONS A JOB SENDS, each held
// to the job's own repository: the review threads of a pull request named by
// owner and repo, and marking ready, resolving and paging a thread named by
// node id, which the door first asks GitHub about with the starter's access.
// Any other query, mutation or variable is refused before it reaches GitHub,
// and every call is recorded.
func TestTheJobGitHubAPIDoorOpensOnlyTheJobsGraphQLOperationsOnItsRepository(t *testing.T) {
	d := newDoorRig(t)
	target := api.FactoryGitHubPath + strconv.Itoa(d.held) + "/graphql"
	threads := map[string]any{"owner": "acme", "repo": "api", "number": 12, "cursor": nil}
	for _, ok := range []string{
		gql(forge.GraphQLReviewThreads, threads),
		gql(forge.GraphQLReviewThreads, map[string]any{"owner": "ACME", "repo": "api", "number": 12, "cursor": "Y3Vy"}),
		gql(forge.GraphQLMarkReady, map[string]any{"id": "PR_api"}),
		gql(forge.GraphQLResolveThread, map[string]any{"id": "THREAD_api"}),
		gql(forge.GraphQLThreadComments, map[string]any{"id": "THREAD_api", "cursor": nil}),
	} {
		if code := d.post(target, testRunnerToken, ok); code != 200 {
			t.Fatalf("%s = %d", ok, code)
		}
	}
	forwarded := len(d.upstream())
	for _, refused := range []struct {
		body string
		code int
	}{
		{gql(forge.GraphQLReviewThreads, map[string]any{"owner": "acme", "repo": "secret", "number": 12, "cursor": nil}), http.StatusForbidden},
		{gql(forge.GraphQLMarkReady, map[string]any{"id": "PR_secret"}), http.StatusForbidden},
		{gql(forge.GraphQLResolveThread, map[string]any{"id": "THREAD_secret"}), http.StatusForbidden},
		{gql(forge.GraphQLMarkReady, map[string]any{"id": "THREAD_api"}), http.StatusForbidden},
		{gql(forge.GraphQLResolveThread, map[string]any{"id": "ISSUE_api"}), http.StatusForbidden},
		{gql(forge.GraphQLMarkReady, map[string]any{"id": "NOPE"}), http.StatusForbidden},
		{gql("mutation($id:ID!){deleteRef(input:{refId:$id}){clientMutationId}}", map[string]any{"id": "PR_api"}), http.StatusNotFound},
		{gql(forge.GraphQLMarkReady+" ", map[string]any{"id": "PR_api"}), http.StatusNotFound},
		{gql(forge.GraphQLMarkReady, map[string]any{"id": "PR_api", "extra": 1}), http.StatusNotFound},
		{gql(forge.GraphQLReviewThreads, map[string]any{"owner": "acme", "repo": "api", "number": "12", "cursor": nil}), http.StatusNotFound},
		{`{"query":` + strconv.Quote(forge.GraphQLMarkReady) + `,"variables":{"id":"PR_api"},"operationName":"x"}`, http.StatusNotFound},
		{"", http.StatusNotFound},
	} {
		if code := d.post(target, testRunnerToken, refused.body); code != refused.code {
			t.Fatalf("%s = %d, want %d", refused.body, code, refused.code)
		}
	}
	if code := d.call("GET", target, testRunnerToken); code != http.StatusNotFound {
		t.Fatalf("GET graphql = %d", code)
	}
	if code := d.post(target, "", gql(forge.GraphQLMarkReady, map[string]any{"id": "PR_api"})); code != http.StatusUnauthorized {
		t.Fatalf("no access = %d", code)
	}
	// Only node lookups reached GitHub for the refused calls: the five
	// refused by node id were each looked up once, nothing else was sent.
	seen := d.upstream()
	if len(seen) != forwarded+5 {
		t.Fatalf("GitHub saw %d calls after the allowed ones, want 5 lookups: %q", len(seen)-forwarded, seen[forwarded:])
	}
	for _, s := range seen {
		if s != "POST /graphql gh-abir" {
			t.Fatalf("GitHub saw %q", s)
		}
	}
	d.mu.Lock()
	sent := append([]string(nil), d.graphql...)
	d.mu.Unlock()
	mutations := 0
	for _, body := range sent {
		if strings.Contains(body, "mutation") {
			mutations++
		}
	}
	if mutations != 2 {
		t.Fatalf("GitHub was sent %d mutations, want the two allowed: %q", mutations, sent)
	}
	var all api.FactoryGitCalls
	d.do(t, "abir", "GET", api.FactoryGitAuditPath, -1, nil, 200, &all)
	classes := []string{}
	for _, c := range all.Calls {
		classes = append(classes, c.Repo+" "+c.Class+" "+strconv.Itoa(c.Status))
	}
	want := "acme/api graphql/reviewThreads 200|acme/api graphql/reviewThreads 200|acme/api graphql/markPullRequestReadyForReview 200|" +
		"acme/api graphql/resolveReviewThread 200|acme/api graphql/reviewThreadComments 200|" +
		"acme/api graphql/reviewThreads 403|acme/api graphql/markPullRequestReadyForReview 403|acme/api graphql/resolveReviewThread 403|" +
		"acme/api graphql/markPullRequestReadyForReview 403|acme/api graphql/resolveReviewThread 403|acme/api graphql/markPullRequestReadyForReview 403|" +
		"acme/api graphql 404|acme/api graphql 404|acme/api graphql 404|acme/api graphql 404|acme/api graphql 404|acme/api graphql 404|" +
		"acme/api refused 404"
	if strings.Join(classes, "|") != want {
		t.Fatalf("the starter reads %q\nwant %q", strings.Join(classes, "|"), want)
	}
}

// A JOB'S GIT DOOR KEEPS THE CLONE'S TIME LIMIT: a git host that never
// finishes answering is given up when the door's wait is up, rather than
// holding the door open for ever.
func TestTheJobGitDoorGivesUpOnAGitHostPastItsWait(t *testing.T) {
	if jobGitWait != 15*time.Minute || api.FactoryCloneWait != 15*time.Minute {
		t.Fatalf("the door's wait = %s, want a direct clone's 15m", jobGitWait)
	}
	d := newDoorRig(t)
	previous := jobGitWait
	jobGitWait = 200 * time.Millisecond
	t.Cleanup(func() { jobGitWait = previous })
	d.mu.Lock()
	d.hang = true
	d.mu.Unlock()
	began := time.Now()
	code := d.call("GET", d.gitURL(d.held, "acme/api", "info/refs?service=git-upload-pack"), testRunnerToken)
	if code != http.StatusBadGateway {
		t.Fatalf("a git host past the wait = %d", code)
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Fatalf("the door took %s past a 200ms wait", took)
	}
}

// THE DOOR SENDS GITHUB ONLY WHAT IT CHECKED: a body whose keys differ only
// in case, or a query in the address, cannot carry another query or another
// node past the check.
func TestTheJobGraphQLDoorSendsGitHubOnlyWhatItChecked(t *testing.T) {
	d := newDoorRig(t)
	target := api.FactoryGitHubPath + strconv.Itoa(d.held) + "/graphql"
	evil := "mutation($id:ID!){deleteRef(input:{refId:$id}){clientMutationId}}"
	for _, body := range []string{
		`{"query":` + strconv.Quote(evil) + `,"QUERY":` + strconv.Quote(forge.GraphQLMarkReady) + `,"variables":{"id":"PR_api"}}`,
		`{"query":` + strconv.Quote(forge.GraphQLMarkReady) + `,"variables":{"id":"PR_secret"},"Variables":{"id":"PR_api"}}`,
		`{"query":` + strconv.Quote(forge.GraphQLMarkReady) + `,"variables":{"id":"PR_secret","ID":"PR_api"}}`,
	} {
		_ = d.post(target, testRunnerToken, body)
	}
	_ = d.post(target+"?query="+url.QueryEscape(evil), testRunnerToken, gql(forge.GraphQLMarkReady, map[string]any{"id": "PR_api"}))
	d.mu.Lock()
	sent := append([]string(nil), d.graphql...)
	d.mu.Unlock()
	for _, body := range sent {
		if strings.Contains(body, "deleteRef") || strings.Contains(body, "PR_secret") {
			t.Fatalf("GitHub was sent %s", body)
		}
	}
	for _, s := range d.upstream() {
		if strings.Contains(s, "deleteRef") || strings.Contains(s, "?") {
			t.Fatalf("GitHub was called at %s", s)
		}
	}
}
