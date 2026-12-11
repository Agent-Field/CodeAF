package serve

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// AN ACTIONS JOB'S LOG COMES THROUGH THE DOOR. GitHub answers a job log with a
// redirect to signed storage; the door fetches it there itself, sends no
// credential, follows nothing further and hands back the log's end. A redirect
// anywhere else, or for any other read, is still refused.
func TestTheJobGitHubAPIDoorFetchesAnActionsLogFromGitHubsLogStorageOnly(t *testing.T) {
	d := newDoorRig(t)
	var mu sync.Mutex
	var storageSaw []string
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		storageSaw = append(storageSaw, r.URL.Path+" auth="+r.Header.Get("Authorization"))
		mu.Unlock()
		if r.URL.Path == "/elsewhere" {
			http.Redirect(w, r, "/log", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, strings.Repeat("setup line\n", 50)+"FAILED: test_widget\n")
	}))
	t.Cleanup(storage.Close)
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the door fetched a log redirect outside GitHub's log storage: %s", r.URL)
	}))
	t.Cleanup(outside.Close)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/api/actions/jobs/7/logs":
			http.Redirect(w, r, storage.URL+"/log?sig=signed", http.StatusFound)
		case "/repos/acme/api/actions/jobs/8/logs":
			http.Redirect(w, r, outside.URL+"/log", http.StatusFound)
		case "/repos/acme/api/actions/jobs/9/logs":
			http.Redirect(w, r, storage.URL+"/elsewhere", http.StatusFound)
		case "/repos/acme/api/pulls/1":
			http.Redirect(w, r, storage.URL+"/log", http.StatusFound)
		default:
			_, _ = io.WriteString(w, "{}")
		}
	}))
	t.Cleanup(gh.Close)
	previousAPI, previousHosts, previousCap := runnerGitHubAPIHook, jobAPILogHostsHook, jobAPILogCap
	runnerGitHubAPIHook, jobAPILogHostsHook, jobAPILogCap = gh.URL, []string{strings.TrimPrefix(storage.URL, "http://")}, 64
	t.Cleanup(func() {
		runnerGitHubAPIHook, jobAPILogHostsHook, jobAPILogCap = previousAPI, previousHosts, previousCap
	})

	base := api.FactoryGitHubPath + strconv.Itoa(d.held)
	get := func(path string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, base+path, nil)
		r.RemoteAddr = "192.0.2.9:1234"
		r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+testRunnerToken)))
		w := httptest.NewRecorder()
		d.h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	code, body := get("/repos/acme/api/actions/jobs/7/logs")
	if code != http.StatusOK || !strings.HasSuffix(body, "FAILED: test_widget\n") || len(body) != 64 {
		t.Fatalf("the log = %d %q, want 200 and its last 64 bytes", code, body)
	}
	for _, refused := range []string{
		"/repos/acme/api/actions/jobs/8/logs", // storage that is not GitHub's
		"/repos/acme/api/actions/jobs/9/logs", // storage that redirects again
		"/repos/acme/api/pulls/1",             // a redirect for any other read
	} {
		if code, _ := get(refused); code != http.StatusBadGateway {
			t.Fatalf("GET %s = %d, want %d", refused, code, http.StatusBadGateway)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(storageSaw, "|") != "/log auth=|/elsewhere auth=" {
		t.Fatalf("GitHub's log storage saw %q: one fetch per log redirect, never a credential", storageSaw)
	}
}

// readTail keeps the end of what it reads, however the reads fall.
func TestReadTailKeepsTheEnd(t *testing.T) {
	text := strings.Repeat("abcdefghij", 50000)
	got, err := readTail(strings.NewReader(text), 1000)
	if err != nil || string(got) != text[len(text)-1000:] {
		t.Fatalf("tail of %d bytes wrong (err %v)", len(got), err)
	}
	got, _ = readTail(strings.NewReader("short"), 1000)
	if string(got) != "short" {
		t.Fatalf("a short body = %q", got)
	}
}
