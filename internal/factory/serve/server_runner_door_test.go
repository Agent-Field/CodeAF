package serve

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// doorRig is an organization whose server runner holds one of abir's jobs,
// with a fake git host and GitHub API behind the job's doors.
type doorRig struct {
	*wsOrg
	host string
	held int

	mu   sync.Mutex
	seen []string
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
		d.mu.Unlock()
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
		{"POST", "/graphql", http.StatusNotFound},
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
		"api POST refused 404|api GET pulls 403|api DELETE refused 404|api GET refused 404|" +
		"api PUT refused 404|api POST refused 404|api PATCH refused 404|api POST refused 404|api POST refused 404"
	if strings.Join(classes, "|") != want {
		t.Fatalf("the starter reads %q\nwant %q", strings.Join(classes, "|"), want)
	}
}
