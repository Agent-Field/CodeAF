package serve

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A JOB'S GITHUB API DOOR AND THE DOORS' RECORD ──────────────────────────
//
// Beside its git door, a job the server runner holds has a GitHub API door,
// /v1/factory/github/{job}/…, for the calls a job makes to publish: who the
// access belongs to (user), reading its own repository's REST API
// (repos/{owner}/{repo}/…), and writing its pull requests and issues. It answers with the GitHub access of the member
// who started the job, like the git door. Every other repository is refused.
// GRAPHQL OPENS ONLY THE OPERATIONS A JOB SENDS ([jobGraphQLOps]), word for
// word, each held to the job's own repository (server_runner_graphql.go).
//
// EVERY CALL THROUGH EITHER DOOR THAT NAMES A JOB IS RECORDED, refused ones
// too: the job, its starter, the repository, the door, the method, the kind of
// call, its status, who called and when. An admin reads every record, the
// member who started a job that job's ([api.FactoryGitAuditPath]).

const (
	jobAuditLimit    = 500
	jobAPIRequestCap = 16 << 20
	jobAPIOnly       = "A job's GitHub API door opens user, its own repository's REST API and the GraphQL a job sends for it only."
)

// runnerGitHubAPIHook replaces the GitHub API the job's API door calls, in
// tests.
var runnerGitHubAPIHook string

func (h *Handler) runnerGitHubAPI() *url.URL {
	base := "https://api.github.com"
	if runnerGitHubAPIHook != "" {
		base = runnerGitHubAPIHook
	}
	u, _ := url.Parse(base)
	return u
}

// doorStatus remembers the status a door call answered with.
type doorStatus struct {
	http.ResponseWriter
	status int
}

func (d *doorStatus) WriteHeader(code int) {
	if d.status == 0 {
		d.status = code
	}
	d.ResponseWriter.WriteHeader(code)
}

func (d *doorStatus) Write(b []byte) (int, error) {
	if d.status == 0 {
		d.status = http.StatusOK
	}
	return d.ResponseWriter.Write(b)
}

// Unwrap lets the git proxy flush through the recorder.
func (d *doorStatus) Unwrap() http.ResponseWriter { return d.ResponseWriter }

var jobAuditMu sync.Mutex

func (h *Handler) jobAuditPath() string {
	if root := h.eventRoot(); root != "" {
		return filepath.Join(root, "factory-git-audit.jsonl")
	}
	return ""
}

// refuseJobDoor answers a door call whose address the door does not open:
// 401 to a caller who is not the runner or the job's own access, else 404,
// recorded against the job as refused, so a job that asks for more than the
// door opens leaves a trace.
func (h *Handler) refuseJobDoor(w http.ResponseWriter, r *http.Request, job int, door, words string) {
	by, ok := h.jobDoorCaller(r, job)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Basic realm="codeaf"`)
		http.Error(w, jobGitSignIn, http.StatusUnauthorized)
		return
	}
	if job <= 0 {
		http.Error(w, words, http.StatusNotFound)
		return
	}
	call := &api.FactoryGitCall{Job: job, Door: door, Method: r.Method, Class: "refused", By: by}
	if h.config.Store != nil {
		if it, err := h.config.Store.Get(job); err == nil {
			call.StartedBy, call.Repo = factory.NormalizeHandle(it.Person()), factory.RepoOf(it)
		}
	}
	rec := &doorStatus{ResponseWriter: w}
	defer h.auditJobDoor(call, rec)
	http.Error(rec, words, http.StatusNotFound)
}

// auditJobDoor records one door call once it has answered. A caller who
// proved nothing is not recorded: anyone could fill the record so.
func (h *Handler) auditJobDoor(call *api.FactoryGitCall, rec *doorStatus) {
	if call.By == "" {
		return
	}
	call.Status = rec.status
	if call.Status == 0 {
		call.Status = http.StatusOK
	}
	call.At = h.clock().UTC().Format("2006-01-02T15:04:05.000000000Z07:00")
	file := h.jobAuditPath()
	if file == "" {
		return
	}
	data, err := json.Marshal(call)
	if err != nil {
		return
	}
	jobAuditMu.Lock()
	defer jobAuditMu.Unlock()
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err == nil {
		_, err = f.Write(append(data, '\n'))
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		log.Print("factory git audit: a door call could not be recorded")
	}
}

// readJobDoorAudit is GET /v1/factory/git-audit[?job=N]: every record for an
// admin, the reader's own jobs' for anyone else, the latest 500, oldest first.
func (h *Handler) readJobDoorAudit(w http.ResponseWriter, r *http.Request) {
	handle, admin, ok := h.factoryViewer(w, r)
	if !ok {
		return
	}
	job := 0
	if q := strings.TrimSpace(r.URL.Query().Get("job")); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n <= 0 {
			h.fail(w, http.StatusBadRequest, "job is a job number.")
			return
		}
		job = n
	}
	calls, err := jobAuditFor(h.jobAuditPath(), func(c api.FactoryGitCall) bool {
		return (job == 0 || c.Job == job) && (admin || c.StartedBy != "" && c.StartedBy == handle)
	})
	if err != nil {
		h.fail(w, http.StatusInternalServerError, "The server could not read the job doors' record.")
		return
	}
	h.write(w, http.StatusOK, api.FactoryGitCalls{Calls: calls})
}

func jobAuditFor(file string, keep func(api.FactoryGitCall) bool) ([]api.FactoryGitCall, error) {
	calls := []api.FactoryGitCall{}
	if file == "" {
		return calls, nil
	}
	jobAuditMu.Lock()
	defer jobAuditMu.Unlock()
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return calls, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		var c api.FactoryGitCall
		if json.Unmarshal(scan.Bytes(), &c) != nil || !keep(c) {
			continue
		}
		calls = append(calls, c)
		if len(calls) > 2*jobAuditLimit {
			calls = append(calls[:0], calls[len(calls)-jobAuditLimit:]...)
		}
	}
	if len(calls) > jobAuditLimit {
		calls = calls[len(calls)-jobAuditLimit:]
	}
	return calls, scan.Err()
}

// jobGitHub is a job's GitHub API door.
func (h *Handler) jobGitHub(w http.ResponseWriter, r *http.Request) {
	jobPart, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, api.FactoryGitHubPath), "/")
	job, err := strconv.Atoi(jobPart)
	if err == nil && job > 0 && strconv.Itoa(job) == jobPart && rest == "graphql" && r.Method == http.MethodPost &&
		!strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2f") {
		h.jobGraphQL(w, r, job)
		return
	}
	repo, class, valid := parseJobAPIRequest(r, rest)
	if err != nil || job <= 0 || strconv.Itoa(job) != jobPart || !valid {
		h.refuseJobDoor(w, r, job, api.FactoryDoorAPI, jobAPIOnly)
		return
	}
	call := &api.FactoryGitCall{Job: job, Repo: repo, Door: api.FactoryDoorAPI, Method: r.Method, Class: class}
	rec := &doorStatus{ResponseWriter: w}
	defer h.auditJobDoor(call, rec)
	key, ok := h.jobDoorOpen(rec, r, job, repo, call)
	if !ok {
		return
	}
	if repo == "" {
		if it, err := h.config.Store.Get(job); err == nil {
			call.Repo = factory.RepoOf(it)
		}
	}
	if r.ContentLength > jobAPIRequestCap {
		http.Error(rec, gitTooLarge, http.StatusRequestEntityTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(rec, r.Body, jobAPIRequestCap)
	if r.Method == http.MethodPut && strings.HasPrefix(rest, "repos/"+repo+"/pulls/") {
		if call.By != FactoryRunner || !h.prepareJobMerge(r, rest, call) {
			http.Error(rec, factory.MergeReviewRequired, http.StatusForbidden)
			return
		}
	}
	h.proxyJobAPI(rec, r, rest, key)
}

// The only PUT the runner sends for a pull request is a merge. Rebuild its
// body so GitHub receives exactly the head checked against the lease, even
// when an input contains duplicate or differently cased JSON keys.
func (h *Handler) prepareJobMerge(r *http.Request, rest string, call *api.FactoryGitCall) bool {
	parts := strings.Split(rest, "/")
	if len(parts) != 6 || parts[5] != "merge" || r.URL.RawQuery != "" {
		return false
	}
	number, err := strconv.Atoi(parts[4])
	if err != nil || number <= 0 || strconv.Itoa(number) != parts[4] {
		return false
	}
	var body struct {
		SHA    string `json:"sha"`
		Method string `json:"merge_method,omitempty"`
	}
	data, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(data, &body) != nil || body.Method != "" && !slices.Contains(factory.MergeMethods, body.Method) {
		return false
	}
	target := factory.MergeRun{By: call.StartedBy, Repo: call.Repo, PR: number, Commit: body.SHA, Method: body.Method}
	if h.workers.desk.CheckServerMerge(call.Job, target) != nil {
		return false
	}
	payload, _ := json.Marshal(body)
	r.Body = io.NopCloser(bytes.NewReader(payload))
	r.ContentLength = int64(len(payload))
	r.Header.Del("Content-Length")
	r.Header.Set("Content-Type", "application/json")
	return true
}

// proxyJobAPI sends r to GitHub's API at rest with key, the starter's access.
func (h *Handler) proxyJobAPI(rec http.ResponseWriter, r *http.Request, rest, key string) {
	target := h.runnerGitHubAPI()
	target.Path = strings.TrimRight(target.Path, "/") + "/" + rest
	target.RawPath = ""
	target.RawQuery = r.URL.RawQuery
	(&httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = target
			pr.Out.Host = ""
			allowed := make(http.Header)
			for _, name := range []string{"Accept", "Accept-Encoding", "Content-Type", "Content-Length", "User-Agent", "If-None-Match", "X-GitHub-Api-Version"} {
				if values := pr.Out.Header.Values(name); len(values) > 0 {
					allowed[http.CanonicalHeaderKey(name)] = values
				}
			}
			pr.Out.Header = allowed
			pr.Out.Trailer = nil
			pr.Out.Header.Set("Authorization", "Bearer "+key)
		},
		Transport: h.runnerGitTransport(),
		ErrorLog:  log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, gitNotAnswering, http.StatusBadGateway)
		},
		ModifyResponse: func(res *http.Response) error {
			// A redirect would leave the door; the job asks again where it
			// points, through the door. The one exception is an Actions job's
			// log, which GitHub only serves from signed storage: the door
			// fetches it itself, without the starter's access.
			if res.StatusCode >= 300 && res.StatusCode < 400 && res.StatusCode != http.StatusNotModified {
				if r.Method == http.MethodGet && jobAPILogPath.MatchString(rest) {
					return h.followJobLog(res)
				}
				return errors.New("upstream redirected")
			}
			res.Header.Del("Set-Cookie")
			return nil
		},
	}).ServeHTTP(rec, r)
}

var (
	// jobAPILogPath is the read GitHub answers with a redirect to signed
	// storage: one Actions job's log.
	jobAPILogPath = regexp.MustCompile(`^repos/[^/]+/[^/]+/actions/jobs/[0-9]+/logs$`)
	// jobAPILogHosts are where GitHub keeps Actions logs; a log redirect to
	// anywhere else is refused. The address itself comes only from GitHub's
	// own redirect, never from the caller. jobAPILogHostsHook replaces them in
	// tests.
	jobAPILogHosts     = []string{".actions.githubusercontent.com", ".blob.core.windows.net"}
	jobAPILogHostsHook []string
	// jobAPILogCap is how much of a log the door hands back: its end, where a
	// failure is.
	jobAPILogCap = 8 << 20
	// jobAPILogWait bounds one fetch from log storage, body included.
	jobAPILogWait = 60 * time.Second
	// jobAPILogFetches bounds the logs fetched at once, and so their memory.
	jobAPILogFetches = make(chan struct{}, 4)
	// jobAPIReads are the parts of its repository a job may read; "" is the
	// repository itself.
	jobAPIReads = map[string]bool{"": true, "pulls": true, "issues": true, "commits": true, "actions": true, "check-suites": true,
		"check-runs": true, "statuses": true, "contents": true, "branches": true, "collaborators": true, "rules": true, "compare": true}
	// jobAPIWrites are the parts a job may write: its pull requests and
	// issues (comments, labels, reviews, a merge it was cleared for).
	jobAPIWrites = map[string]bool{"pulls": true, "issues": true}
	jobAPINumber = regexp.MustCompile(`^[0-9]+$`)
	jobAPISHA    = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
)

// parseJobAPIRequest reads user or repos/{owner}/{repo}[/…] and answers the
// repository it names ("" for user) and the call's class: its path's shape
// after the repository, numbers as :n and commits as :sha, at most three
// parts.
func parseJobAPIRequest(r *http.Request, rest string) (repo, class string, ok bool) {
	switch r.Method {
	case http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodPut:
	default:
		return "", "", false
	}
	if rest == "" || strings.ContainsAny(rest, "\\\x00") || strings.Contains(rest, "..") ||
		strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2f") || path.Clean("/"+rest) != "/"+rest {
		return "", "", false
	}
	if rest == "user" {
		return "", "user", r.Method == http.MethodGet
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 3 || parts[0] != "repos" || !gitName.MatchString(parts[1]) || !gitName.MatchString(parts[2]) {
		return "", "", false
	}
	// ONLY WHAT A JOB DOES TO PUBLISH: reading its repository, and writing
	// its pull requests and issues. A repository's settings, collaborators,
	// hooks, keys, protection and ownership are never a job's to change.
	area := ""
	if len(parts) > 3 {
		area = parts[3]
	}
	if r.Method == http.MethodGet && !jobAPIReads[area] || r.Method != http.MethodGet && !jobAPIWrites[area] {
		return "", "", false
	}
	shape := []string{}
	for _, p := range parts[3:] {
		switch {
		case jobAPINumber.MatchString(p):
			p = ":n"
		case jobAPISHA.MatchString(p):
			p = ":sha"
		}
		if len(shape) < 3 {
			shape = append(shape, p)
		}
	}
	class = strings.Join(shape, "/")
	if class == "" {
		class = "repo"
	}
	return parts[1] + "/" + parts[2], class, true
}

// followJobLog answers res, GitHub's redirect for an Actions job's log, with
// the log itself: fetched from GitHub's log storage over HTTPS, sending no
// credential (the address is already signed) and following nothing further,
// and cut to its last jobAPILogCap bytes.
func (h *Handler) followJobLog(res *http.Response) error {
	where, err := res.Location()
	if err != nil || !jobLogHostAllowed(where) {
		return errors.New("upstream redirected outside GitHub's log storage")
	}
	ctx, cancel := context.WithTimeout(res.Request.Context(), jobAPILogWait)
	defer cancel()
	select {
	case jobAPILogFetches <- struct{}{}:
		defer func() { <-jobAPILogFetches }()
	case <-ctx.Done():
		return ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, where.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "codeaf-factory")
	got, err := h.runnerGitTransport().RoundTrip(req)
	if err != nil {
		return err
	}
	defer got.Body.Close()
	status := http.StatusOK
	var tail []byte
	switch got.StatusCode {
	case http.StatusOK:
		if tail, err = readTail(got.Body, jobAPILogCap); err != nil {
			return err
		}
	case http.StatusNotFound, http.StatusGone:
		// GitHub keeps Actions logs for a limited time: an expired log is gone,
		// not a door that is not answering.
		status, tail = http.StatusNotFound, []byte("That Actions log is no longer kept.\n")
	default:
		return errors.New("GitHub's log storage did not answer with the log")
	}
	_ = res.Body.Close()
	res.StatusCode, res.Status = status, strconv.Itoa(status)+" "+http.StatusText(status)
	res.Header = http.Header{"Content-Type": {"text/plain; charset=utf-8"}}
	res.Header.Set("Content-Length", strconv.Itoa(len(tail)))
	res.ContentLength = int64(len(tail))
	res.Body = io.NopCloser(bytes.NewReader(tail))
	return nil
}

// jobLogHostAllowed says whether u is GitHub's Actions log storage, over HTTPS.
func jobLogHostAllowed(u *url.URL) bool {
	hosts, scheme, host := jobAPILogHosts, "https", strings.ToLower(u.Hostname())
	if jobAPILogHostsHook != nil {
		// Tests' storage is a local server: its address, port included.
		hosts, scheme, host = jobAPILogHostsHook, u.Scheme, u.Host
	}
	if u.Scheme != scheme || u.User != nil || u.Hostname() == "" {
		return false
	}
	if jobAPILogHostsHook == nil && u.Port() != "" && u.Port() != "443" {
		return false
	}
	for _, allowed := range hosts {
		if strings.HasPrefix(allowed, ".") && strings.HasSuffix(host, allowed) || host == allowed {
			return true
		}
	}
	return false
}

// readTail reads r to its end and answers its last most bytes.
func readTail(r io.Reader, most int) ([]byte, error) {
	buf := make([]byte, 0, 64<<10)
	chunk := make([]byte, 64<<10)
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if len(buf) > 2*most {
			buf = append(buf[:0], buf[len(buf)-most:]...)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if len(buf) > most {
		buf = buf[len(buf)-most:]
	}
	return buf, nil
}
