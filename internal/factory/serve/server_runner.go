package serve

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// ── THE ORGANIZATION'S SERVER RUNNER ───────────────────────────────────────
//
// In an organization, Factory runs on the organization's server. Its stack's
// runner registers here with the runner's own service access (the one the
// operator's ./setup.sh made for the Factory model door), not with anyone's
// sign-in, and attaches under the reserved service identity
// [factory.ServerRunnerHandle]. It may lease any member's job
// ([lease.Worker.Server]); a person's runner keeps its own rule (that
// person's jobs, and unassigned work it consented to).
//
// EACH JOB RUNS AS THE MEMBER WHO STARTED IT. Its model calls go through the
// Factory model door with the job's own access (factory_meter.go), and its
// git through the job's git door ([api.FactoryGitPath]), which calls the git
// host with that member's own GitHub access. A job whose starter has none is
// not leased: it asks them in Needs you ([factory.QKindGitHubAccess]).

// serverRunnerAttach is a runner registration made with the runner's service
// access: the server runner's, answered before any sign-in is asked for.
func (h *Handler) serverRunnerAttach(r *http.Request) bool {
	return r.Method == http.MethodPost && (r.URL.Path == "/v1/workers/attach" || r.URL.Path == "/v1/runners/attach") &&
		h.mode() == api.FactoryTeam && h.runnerServiceAccess(bearer(r))
}

// runnerServiceAccess is whether token is the Factory runner's service access.
func (h *Handler) runnerServiceAccess(token string) bool {
	fc := h.config.FactoryMeter
	if fc == nil || fc.state == nil || !FactoryServiceAccessShape(token) {
		return false
	}
	service, _, ok := fc.state.who(token, h.clock())
	return ok && service == FactoryRunner
}

// memberGitHubHook replaces the members' GitHub access in tests.
var memberGitHubHook func(handle string) (string, error)

// memberGitHub is the GitHub access a member holds on this server: their own
// stored access first, else the access their GitHub sign-in holds. "" is none.
func (h *Handler) memberGitHub(handle string) (string, error) {
	if memberGitHubHook != nil {
		return memberGitHubHook(handle)
	}
	handle = factory.NormalizeHandle(handle)
	if handle == "" {
		return "", nil
	}
	if key, _, err := h.hostedKeyLookup()(handle, "github"); err != nil || key != "" {
		return key, err
	}
	return h.signedGitHub(handle)
}

// CheckReadAccess is the GitHub access of the member with handle, lent to the
// organization's server for ONE read: the check runs of that member's own job's
// pull request, when the server's own connection is refused them (a
// fine-grained token never can read them). "" is none. It is always "" outside
// team mode: a personal factory keeps its own token.
func (h *Handler) CheckReadAccess(handle string) (string, error) {
	if h.mode() != api.FactoryTeam {
		return "", nil
	}
	return h.memberGitHub(handle)
}

// Background work must renew access without extending the person's visit.
func (h *Handler) signedGitHub(handle string) (string, error) {
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	if h.sessions.err != nil {
		return "", h.sessions.err
	}
	var latest accessSession
	var key string
	for hash, s := range h.sessions.ids {
		if profileHandle(s) == handle && s.hasGitHubAccess(h.now()) && h.sessionUsable(s) && (key == "" || s.created.After(latest.created)) {
			key, latest = hash, s
		}
	}
	if key == "" {
		return "", nil
	}
	if err := h.refreshSession(context.Background(), key, &latest); err != nil {
		// Renewal drops the lock and can outlast the token or the session.
		current := h.sessions.ids[key]
		if errors.Is(err, factorygithub.ErrRefreshUnavailable) && current.id == latest.id &&
			current.githubToken != "" && h.sessionUsable(current) && h.now().Before(current.githubExpires) {
			return current.githubToken, nil
		}
		return "", err
	}
	return latest.githubToken, nil
}

// withMemberGitHub marks a request to an organization's server as its
// caller's ([factorygithub.WithMember]): every GitHub read the server makes
// for it (a create's read of the repository's pipeline, a start's recheck of
// its issue, its code owners) uses the caller's own GitHub access, the access
// the job doors use, never a connection the server holds. A caller with none
// is refused in words ([factory.NeedsGitHubAccess]). The server runner reads as
// nobody: its jobs reach GitHub through their own doors.
func (h *Handler) withMemberGitHub(r *http.Request, worker bool) *http.Request {
	if h.mode() != api.FactoryTeam {
		return r
	}
	if worker && lease.ServerRunner(requestWorker(r)) {
		return r.WithContext(factorygithub.WithMember(r.Context(), "", nil))
	}
	return r.WithContext(factorygithub.WithCaller(r.Context(), func() (string, error) { return h.callerHandle(r) }, h.memberGitHub))
}

func (s accessSession) hasGitHubAccess(now time.Time) bool {
	valid := s.githubToken != "" && (s.githubExpires.IsZero() || now.Before(s.githubExpires))
	return !s.githubExpired && (valid || s.githubRefresh != "")
}

// Take one snapshot before spending and lease locks. Only a job asking
// for its credential may open a key or consume a rotating refresh token.
func (h *Handler) runnerGitHubAccess() (map[string]bool, error) {
	access := make(map[string]bool)
	if h.personKeys == nil && h.personKeysErr != nil {
		return nil, h.personKeysErr
	}
	if h.personKeys != nil {
		var err error
		access, err = h.personKeys.GitHubKeyHolders(h.clock())
		if err != nil {
			return nil, err
		}
	}
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	if h.sessions.err != nil {
		return access, h.sessions.err
	}
	now := h.now()
	// A nil member set means the link itself is active. Counted links
	// instead retain exactly the people whose uses are still recorded.
	links := sync.OnceValues(func() (map[string]map[string]bool, error) {
		rows, err := h.links.Load(h.config.TokensPath)
		if err != nil {
			return nil, err
		}
		index := make(map[string]map[string]bool, len(rows))
		for _, row := range rows {
			if row.Counted() {
				members := make(map[string]bool)
				for _, j := range row.Members() {
					members[j.Profile.Handle] = true
				}
				index[row.ID] = members
			} else if linkActive(row, now) {
				index[row.ID] = nil
			}
		}
		return index, nil
	})
	var unknown error
	for _, s := range h.sessions.ids {
		person := profileHandle(s)
		if person == "" || access[person] || !s.hasGitHubAccess(now) {
			continue
		}
		if ok, err := h.sessionAlive(s); err != nil {
			unknown = err
			continue
		} else if !ok {
			continue
		}
		if s.tokenID != "" {
			index, err := links()
			if err != nil {
				unknown = err
				continue
			}
			members, found := index[s.tokenID]
			if !found || members != nil && !members[s.profile.Handle] {
				continue
			}
		}
		access[person] = true
	}
	return access, unknown
}

type githubAccessAsk struct {
	person, machine string
}

func (h *Handler) askGitHubAccess(asks map[int]githubAccessAsk) {
	if h.config.Store == nil || len(asks) == 0 {
		return
	}
	cutoff := h.workers.now().Add(-h.runnerOfflineAfter())
	for id, ask := range asks {
		if h.personalFallbackOnline(ask.person, ask.machine, cutoff) {
			continue
		}
		_ = h.config.Store.Update(id, func(it *factory.Item) error {
			if it.Person() != ask.person || it.WorktreeMachine != ask.machine || !factory.AskGitHubAccess(it) {
				return errGitHubAskStale
			}
			return nil
		})
	}
}

// answerGitHubAccess answers a job waiting on its starter's GitHub access:
// yes sends it back to the queue once the access is there, no stops it.
func (h *Handler) answerGitHubAccess(w http.ResponseWriter, r *http.Request, it factory.Item, yes bool) {
	if !yes {
		h.stop(w, r, it)
		return
	}
	key, err := h.memberGitHub(it.Person())
	if h.failed(w, err) {
		return
	}
	if key == "" {
		h.fail(w, http.StatusConflict, factory.GitHubAccessStill)
		return
	}
	err = h.config.Store.Update(it.ID, func(cur *factory.Item) error {
		if !factory.GitHubAccessGiven(cur) {
			return errGitHubAskStale
		}
		return nil
	})
	if errors.Is(err, errGitHubAskStale) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	h.finish(w, err)
}

// runnerGitHostsHook replaces the git hosts the job git door reaches, in tests.
var runnerGitHostsHook []string

// runnerGitHosts is where the job git door may go: the hosts chats' git
// reaches (CODEAF_HOSTED_GIT_HOSTS) when hosted chats are on, else GitHub.
func (h *Handler) runnerGitHosts() []string {
	if runnerGitHostsHook != nil {
		return runnerGitHostsHook
	}
	if hc := h.config.Hosted; hc != nil && hc.state != nil && len(hc.state.gitHosts) > 0 {
		return hc.state.gitHosts
	}
	return []string{"https://github.com"}
}

func (h *Handler) runnerGitTransport() http.RoundTripper {
	if hc := h.config.Hosted; hc != nil && hc.state != nil && hc.state.modelTransport != nil {
		return hc.state.modelTransport
	}
	return runnerGitDefaultTransport
}

// jobGitWait bounds one fetch through a job's git door: a runner's own limit
// on a clone ([api.FactoryCloneWait]), so neither side outlasts the other.
var jobGitWait = api.FactoryCloneWait

var runnerGitDefaultTransport = &http.Transport{Proxy: nil, ResponseHeaderTimeout: 60 * time.Second, IdleConnTimeout: 90 * time.Second}

// The job git door's own refusals.
const (
	jobGitSignIn    = "Only the organization's server runner uses this git door."
	jobGitNotHeld   = "The server runner does not hold that job now."
	jobGitNoAccess  = "The person who started this job has no GitHub access on this server."
	jobGitOtherRepo = "This job's git door opens its own repository only."
)

func (h *Handler) jobGitPath(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, api.FactoryGitPath) || strings.HasPrefix(r.URL.Path, api.FactoryGitHubPath)
}

// jobDoorCaller is who opens a job's door: the server runner with its service
// access (by "runner"), or the step's node with the job's own git access
// (cfg_…, by "job"), which opens that one job's door and no other. The job's
// model access (cfj_…) opens no door. ok is false for
// anyone else.
func (h *Handler) jobDoorCaller(r *http.Request, job int) (by string, ok bool) {
	password := ""
	if _, p, basic := r.BasicAuth(); basic {
		password = p
	} else {
		password = bearer(r)
	}
	if h.runnerServiceAccess(password) {
		return FactoryRunner, true
	}
	fc := h.config.FactoryMeter
	if fc == nil || fc.state == nil {
		return "", false
	}
	owner, live := fc.state.gitJob(password, h.clock())
	return "job", live && owner == job
}

// jobDoorOpen answers the job a door call names once it may go through: its
// caller is the runner or the job's own access, the server runner holds the
// job now, and repo is the job's own. Otherwise it has answered w. The key is
// the GitHub access of the member who started the job.
func (h *Handler) jobDoorOpen(w http.ResponseWriter, r *http.Request, job int, repo string, call *api.FactoryGitCall) (key string, ok bool) {
	by, ok := h.jobDoorCaller(r, job)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Basic realm="codeaf"`)
		http.Error(w, jobGitSignIn, http.StatusUnauthorized)
		return "", false
	}
	call.By = by
	if h.config.Store != nil {
		if it, err := h.config.Store.Get(job); err == nil {
			call.StartedBy = factory.NormalizeHandle(it.Person())
		}
	}
	if h.workers == nil || h.workers.desk == nil || h.config.Store == nil {
		http.Error(w, jobGitNotHeld, http.StatusForbidden)
		return "", false
	}
	held, err := h.workers.desk.Live()
	if err != nil {
		http.Error(w, jobGitNotHeld, http.StatusServiceUnavailable)
		return "", false
	}
	holds := false
	for _, l := range held {
		holds = holds || l.Job == job && factory.NormalizeHandle(l.Handle) == factory.ServerRunnerHandle
	}
	if !holds {
		http.Error(w, jobGitNotHeld, http.StatusForbidden)
		return "", false
	}
	it, err := h.config.Store.Get(job)
	if err != nil {
		http.Error(w, jobGitNotHeld, http.StatusForbidden)
		return "", false
	}
	// ONE JOB OPENS ITS OWN REPOSITORY, never every one its starter's
	// access reaches.
	if repo != "" && !strings.EqualFold(repo, factory.RepoOf(it)) {
		http.Error(w, jobGitOtherRepo, http.StatusForbidden)
		return "", false
	}
	call.StartedBy = factory.NormalizeHandle(it.Person())
	key, err = h.memberGitHub(it.Person())
	if err != nil && !errors.Is(err, errGitHubExpired) {
		http.Error(w, gitAccessUnreadable, http.StatusForbidden)
		return "", false
	}
	if key == "" {
		http.Error(w, jobGitNoAccess, http.StatusForbidden)
		return "", false
	}
	return key, true
}

// jobGit is a job's git door: the git host is called with the GitHub access
// of the member who started the job the server runner holds. Every call that
// names a job is recorded ([api.FactoryGitAuditPath]).
func (h *Handler) jobGit(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, api.FactoryGitHubPath) {
		h.jobGitHub(w, r)
		return
	}
	jobPart, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, api.FactoryGitPath), "/")
	job, err := strconv.Atoi(jobPart)
	request, valid := parseGitRequest(r, rest)
	if err != nil || job <= 0 || strconv.Itoa(job) != jobPart || !valid {
		h.refuseJobDoor(w, r, job, api.FactoryDoorGit, gitNoSuchPlace)
		return
	}
	call := &api.FactoryGitCall{Job: job, Repo: request.repo, Door: api.FactoryDoorGit, Method: r.Method, Class: gitCallClass(request.service)}
	rec := &doorStatus{ResponseWriter: w}
	defer h.auditJobDoor(call, rec)
	key, ok := h.jobDoorOpen(rec, r, job, request.repo, call)
	if !ok {
		return
	}
	var target *url.URL
	for _, origin := range h.runnerGitHosts() {
		if u, err := url.Parse(origin); err == nil && u.Host == request.host {
			target = u
			break
		}
	}
	if target == nil {
		http.Error(rec, gitHostDenied, http.StatusForbidden)
		return
	}
	// A FETCH THROUGH THE DOOR KEEPS A DIRECT CLONE'S TIME LIMIT: a git
	// host that never finishes answering is given up, not held open for
	// ever. A push keeps the no limit a direct push has.
	if call.Class == "fetch" {
		ctx, cancel := context.WithTimeout(r.Context(), jobGitWait)
		defer cancel()
		r = r.WithContext(ctx)
	}
	proxyGit(rec, r, target, request, key, h.runnerGitTransport(), func() {})
}

// gitCallClass is a git call's kind: a fetch or a push.
func gitCallClass(service string) string {
	if service == "git-receive-pack" {
		return "push"
	}
	return "fetch"
}

// errGitHubAskStale leaves a job that is no longer queued, or already asks,
// unwritten.
var errGitHubAskStale = errors.New("this job no longer waits on GitHub access")
