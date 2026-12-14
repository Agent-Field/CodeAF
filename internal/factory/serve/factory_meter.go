package serve

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	lanes "github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/provider/modelapi"
)

// ── THE FACTORY'S MODEL DOOR ───────────────────────────────────────────────
//
// In an organization the Factory's services (the runner, SWE-AF and PR-AF) are
// given this server's address in place of their provider's, and a credential
// that is NOT a provider key. The real key stays on this server, which makes
// every call, quotes it against the job's budget and the organization's caps
// BEFORE it is made, and books it in the Factory ledger at what the provider
// billed. The ledger is separate from the chat spend table: Factory money is
// never in anyone's My space, a chat's total or a chat limit.
//
// Two credentials open the door:
//
//   - a job's own access (cfj_…), minted here when the runner registers the
//     job's grant and forwarded by the runner to the step's node, which
//     attributes each call exactly, as that node's;
//   - a service access (cfs_… from ./setup.sh), one per Factory service, for SWE-AF and PR-AF:
//     pinned programs that read one key from their environment and cannot carry
//     a job's. Their calls are attributed to the one live grant that names the
//     service. With several live at once the call is booked to no job and is
//     held to the smallest room any of them has left, so attribution can be lost
//     but a budget is never passed.
//
// Only the runner's service access may register a grant.

const (
	// FactoryRunner is the service name of the runner, the one service that
	// may register a job's grant.
	FactoryRunner = "runner"

	factoryJobTokenPrefix = "cfj_"
	// factoryGitTokenPrefix is a job's own git access, minted with its model
	// access: it opens the job's git doors and no model call. Its kept hash is
	// marked factoryGitHashMark so a restart knows which kind it was.
	factoryGitTokenPrefix = "cfg_"
	factoryGitHashMark    = "git:"
	// factoryGrantTTL is how long a grant lives without being registered
	// again; the runner registers each step as it dispatches it.
	factoryGrantTTL       = 24 * time.Hour
	factoryModelInFlight  = 8
	factoryAccessBodyCap  = 64 << 10
	factoryTopLimit       = 5
	factoryModelEnded     = "This Factory model access has ended."
	factoryRegisterRunner = "Only the Factory runner may open model access for a job."
	factoryBadGrant       = "A grant names a job number above zero, and a role of worker, planner or checker."
	factoryNoSuchGrant    = "There is no model access for that job."
	factoryLimitCheck     = "The Factory's budgets could not be checked just now."
	factoryTooLarge       = "That request is larger than one Factory model call may carry."
	factoryModelBodyCap   = 64 << 20
	// factoryDust is the money below which a room counts as used up.
	factoryDust = 1e-12
	factoryBusy = "This job is making as many model requests as it may at once. Try again in a moment."

	factoryJobWords   = "Factory job #%d has reached its budget of %s, so it is paused. %s can raise the budget or stop the job."
	factoryJobStarter = "The person who started it"
	factoryRepoWords  = "The repository %s has reached its monthly Factory cap of %s, so its jobs are paused. An admin can raise the cap in the organization's policy."
	factoryTeamWords  = "The team %s has reached its monthly Factory cap of %s, so its jobs are paused. An admin can raise the cap in the organization's policy."
	factoryOrgWords   = "The organization has reached its monthly Factory cap of %s, so Factory jobs are paused. An admin can raise the cap in the organization's policy."
)

// FactoryServiceAccessShape says token can be a Factory service's access: at
// least 32 printable characters with no space, and neither a job's access nor
// shaped like a provider key (sk-…), so a key pasted where an access belongs is
// refused rather than honoured. ./setup.sh writes them as cfs_ and 64 hex
// characters; a platform's secret generator may write the hex alone.
func FactoryServiceAccessShape(token string) bool {
	return len(token) >= 32 && !strings.HasPrefix(token, factoryJobTokenPrefix) && !strings.HasPrefix(token, factoryGitTokenPrefix) && !strings.HasPrefix(strings.ToLower(token), "sk-") &&
		strings.IndexFunc(token, func(r rune) bool { return r < 0x21 || r > 0x7e }) < 0
}

// FactoryMeterConfig turns the Factory's model door on. Nil, the default,
// registers nothing and changes no path's answer.
type FactoryMeterConfig struct {
	// Upstream is the provider base the door calls; empty is the provider's own.
	Upstream string
	// UpstreamKey is the provider key the door calls with. Empty falls back to
	// the organization's key saved in Settings.
	UpstreamKey string
	// Services maps each Factory service's name to its service access (cfs_…).
	Services map[string]string
	// ModelURL is the door's address as the services reach it, told back in a
	// grant; empty answers the path alone.
	ModelURL string
	// CompleterFor builds the funnel one call goes out through.
	CompleterFor func(base, key string) func(model string) modelapi.Completer
	// ModelPrice is the catalog's published price per token, for quotes.
	ModelPrice func(model string) (input, output float64, known bool)

	state *factoryMeterState
}

type factoryGrant struct {
	api.FactoryModelGrant
	// Run is assigned by the server and persisted with the grant.
	Run     int `json:"run,omitempty"`
	expires time.Time
	// capped is the sentence of the limit that stopped the job, and limit its
	// kind (job, repo, team, org); both empty while the grant is open.
	capped, limit string
	// quote is the refused call's quote, 0 when a billed call capped it.
	quote float64
}

// Calls without a published price still block approval until they finish.
type factoryHoldTotal struct {
	usd   float64
	calls int
}

type factoryMeterState struct {
	mu       sync.Mutex
	grants   map[int]*factoryGrant
	tokens   map[string]int    // sha256 of a job access to its job
	gitToks  map[string]int    // sha256 of a job's git access to its job
	services map[string]string // sha256 of a service access to its name
	models   map[string]*factoryModel
	// held is the quotes of the calls still out, by the limit they count
	// toward ("job:21:0", "repo:acme/api", "team:Platform", "org"). A call is
	// quoted against each limit's room less what is held on it, so calls in
	// flight together never pass a limit between them.
	held     map[string]factoryHoldTotal
	closed   bool
	upstream *url.URL
	proxy    *http.Transport
	// keep is the Factory store grants are kept in, so a job's access
	// outlives a restart; nil keeps them in memory alone.
	keep *store.Store
}

// factoryModel is the metered model server of one attribution (a job, or a
// service's unattributed calls) while it has calls in flight.
type factoryModel struct {
	server   *modelapi.Server
	inFlight int
	// call is the attribution of the call the bank is booking; the bank is
	// told one charge at a time.
	mu   sync.Mutex
	call factoryAttribution
}

type factoryAttribution struct {
	jobOnly float64
	run     int
	grant   api.FactoryModelGrant
	service string
}

// key names one attribution's metered server: every call on it books to the
// same job, step, role and service.
func (a factoryAttribution) key() string {
	g := a.grant
	return strings.Join([]string{a.service, jobPool(g.Job, a.run), strconv.FormatFloat(a.jobOnly, 'g', -1, 64), g.Step, g.Role, g.Repo, g.StartedBy, g.Team}, "\x00")
}

func jobPool(job, run int) string { return fmt.Sprintf("job:%d:%d", job, run) }

type factoryLimit struct {
	// A refusal applies only to the grant that was current at admission.
	grant   *factoryGrant
	jobOnly float64
	run     int
	kind    string // api.FactoryLimitJob, …Repo, …Team or …Org
	words   string
	room    float64
	set     bool
	// pools are every limit the call counts toward, binding or not.
	pools []string
}

func (h *Handler) factoryMeterRoutes() {
	fc := h.config.FactoryMeter
	if fc == nil {
		return
	}
	own := *fc
	own.state = &factoryMeterState{grants: map[int]*factoryGrant{}, tokens: map[string]int{}, gitToks: map[string]int{}, services: map[string]string{},
		models: map[string]*factoryModel{}, held: map[string]factoryHoldTotal{}, proxy: http.DefaultTransport.(*http.Transport).Clone()}
	for name, token := range fc.Services {
		if name = strings.TrimSpace(name); name != "" && FactoryServiceAccessShape(token) {
			own.state.services[bearerHash(token)] = name
		}
	}
	if u, err := url.Parse(strings.TrimRight(fc.Upstream, "/")); err == nil && u.Host != "" {
		own.state.upstream = u
	}
	own.state.keep = h.config.Store
	own.state.load(h.clock())
	h.config.FactoryMeter = &own
	h.read(api.FactorySpendPath, h.factorySpend)
	h.read(api.FactorySpendPath+"/jobs/{job}", h.factoryJobSpend)
	h.read(api.FactorySpendPath+"/top", h.factoryTopSpend)
	h.read(api.FactoryGitAuditPath, h.readJobDoorAudit)
}

// factoryMeterPath says a request is for the door or its grants, which prove
// themselves with a Factory credential and are answered before sign-in.
func (h *Handler) factoryMeterPath(r *http.Request) bool {
	fc := h.config.FactoryMeter
	return fc != nil && fc.state != nil && (strings.HasPrefix(r.URL.Path, api.FactoryModelPath+"/") ||
		r.URL.Path == api.FactoryModelAccessPath || strings.HasPrefix(r.URL.Path, api.FactoryModelAccessPath+"/"))
}

func (h *Handler) factoryMeter(w http.ResponseWriter, r *http.Request) {
	st := h.config.FactoryMeter.state
	token := bearer(r)
	service, job, ok := st.who(token, h.clock())
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="factory-model"`)
		writeHostedModelError(w, http.StatusUnauthorized, factoryModelEnded)
		return
	}
	if strings.HasPrefix(r.URL.Path, api.FactoryModelAccessPath) {
		if service != FactoryRunner || job != 0 {
			writeHostedModelError(w, http.StatusForbidden, factoryRegisterRunner)
			return
		}
		h.factoryGrants(w, r)
		return
	}
	if service == FactoryRunner {
		// The runner's own calls name the job they are for; one naming none is no job's.
		if job, ok = st.runnerJob(r.Header.Get(provider.FactoryJobHeader), h.clock()); !ok {
			writeHostedModelError(w, http.StatusForbidden, factoryNoSuchGrant)
			return
		}
	}
	rest := strings.TrimPrefix(r.URL.Path, api.FactoryModelPath+"/")
	if strings.ContainsAny(rest, "\\\x00") || path.Clean("/"+rest) != "/"+strings.TrimSuffix(rest, "/") {
		modelRefuse(w, http.StatusNotFound, modelNoSuchPlace)
		return
	}
	switch {
	case r.Method == http.MethodPost && "/"+rest == hostedCompletionPath:
		h.factoryCompletion(w, r, service, job)
	case r.Method == http.MethodGet && (rest == "models" || strings.HasPrefix(rest, "models/")):
		h.factoryModels(w, r, rest)
	default:
		modelRefuse(w, http.StatusNotFound, modelNoSuchPlace)
	}
}

// who answers whose credential a bearer is: a service's (job 0), or a job's
// own (no service, job above zero), which the runner hands the step's node.
// Unknown and expired fail closed.
func (st *factoryMeterState) who(token string, now time.Time) (service string, job int, ok bool) {
	hash := bearerHash(token)
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case FactoryServiceAccessShape(token):
		service, ok = st.services[hash]
		return service, 0, ok
	case strings.HasPrefix(token, factoryJobTokenPrefix):
		job, ok = st.tokens[hash]
		if g := st.grants[job]; !ok || g == nil || !now.Before(g.expires) {
			return "", 0, false
		}
		return "", job, true
	}
	return "", 0, false
}

// gitJob is the job a git access (cfg_…) opens the doors of, while its grant
// lives.
func (st *factoryMeterState) gitJob(token string, now time.Time) (int, bool) {
	if !strings.HasPrefix(token, factoryGitTokenPrefix) {
		return 0, false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	job, ok := st.gitToks[bearerHash(token)]
	if g := st.grants[job]; !ok || g == nil || !now.Before(g.expires) {
		return 0, false
	}
	return job, true
}

// runnerJob is the job a runner call names in [provider.FactoryJobHeader]: 0
// for none, and not ok when it names a job with no live access, so a job's
// call is never quietly booked to no job.
func (st *factoryMeterState) runnerJob(header string, now time.Time) (int, bool) {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0, true
	}
	job, err := strconv.Atoi(header)
	if err != nil || job <= 0 || strconv.Itoa(job) != header {
		return 0, false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	g := st.grants[job]
	return job, g != nil && now.Before(g.expires)
}

// attribution is the grant a call belongs to: the job's own, or the one live
// grant naming the service. candidates are every live grant naming it, which
// bound an unattributed call. capped is the sentence of the cap a named job is
// paused at: no call for it goes out until the runner opens it again.
//
// The runner's own calls are never guessed at: they name their job or are no
// job's, so a call that is no job's is not booked to the one job that is live.
func (st *factoryMeterState) attribution(service string, job int, now time.Time) (attr factoryAttribution, candidates []api.FactoryModelGrant, capped string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	attr.service = service
	if job > 0 {
		g := st.grants[job]
		if g == nil { // ended since the credential was checked
			return attr, nil, factoryModelEnded
		}
		attr.grant, capped = g.FactoryModelGrant, g.capped
		// A job's own access is carried by the node the step went to: its
		// calls are that node's, which the runner copies into the job as what
		// its node spent. The runner's calls naming the job stay the runner's.
		if service == "" {
			attr.service = FactoryRunner
			if i := slices.IndexFunc(attr.grant.Services, func(s string) bool { return s != "" && s != FactoryRunner }); i >= 0 {
				attr.service = attr.grant.Services[i]
			}
		}
		return attr, []api.FactoryModelGrant{attr.grant}, capped
	}
	if service == FactoryRunner {
		return attr, nil, ""
	}
	for _, g := range st.grants {
		if now.Before(g.expires) && slices.Contains(g.Services, service) {
			candidates = append(candidates, g.FactoryModelGrant)
		}
	}
	slices.SortFunc(candidates, func(a, b api.FactoryModelGrant) int { return a.Job - b.Job })
	if len(candidates) == 1 {
		attr.grant = candidates[0]
	}
	return attr, candidates, ""
}

// room is what the call may still spend: the smallest room among the job's
// budget, its repo's and team's monthly caps and the organization's, with the
// sentence of the limit that binds. An unattributed call is held to the
// smallest room of every job it might belong to.
//
// held is the quotes of the calls still out, by limit (nil leaves them out).
// jobs false leaves out each job's own budget: the caps alone.
func (h *Handler) factoryRoom(candidates []api.FactoryModelGrant, held map[string]factoryHoldTotal, jobs bool) (factoryLimit, error) {
	policy, err := h.config.Store.OrgPolicy()
	if err != nil {
		return factoryLimit{}, err
	}
	limits := policy.Factory
	since := monthStart(h.clock())
	var best factoryLimit
	var pools []string
	consider := func(kind, pool, words string, capUSD, spent float64) {
		// An uncapped job can still have a call outstanding at retry.
		pools = append(pools, pool)
		if capUSD <= 0 {
			return
		}
		if room := capUSD - spent - held[pool].usd; !best.set || room < best.room {
			best = factoryLimit{kind: kind, words: words, room: room, set: true}
		}
	}
	// ONE READ PER FIGURE, NOT PER CANDIDATE. A service access stands for every
	// live build naming it, and every call it makes is checked here under the
	// meter's lock: the builds' own spends are read together, and a repo's or a
	// team's month, which many builds share, is read once.
	monthlies := map[string]float64{}
	monthly := func(by store.FactoryGroup, key string) (float64, error) {
		memo := string(by) + "\x00" + key
		if spent, ok := monthlies[memo]; ok {
			return spent, nil
		}
		spent, err := h.config.Store.FactorySpendSince(since, by, key)
		if err == nil {
			monthlies[memo] = spent
		}
		return spent, err
	}
	// The runner reuses its open grant across conversation steps. A retry
	// can lower the job cap while that grant still has the old budget.
	var job factory.Item
	if jobs && len(candidates) == 1 {
		job, _, err = h.config.Store.GetReadOnly(candidates[0].Job)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return factoryLimit{}, err
		}
	}
	var jobSpends map[int]float64
	var runs map[int]int
	var jobOnly float64
	if jobs && len(candidates) > 1 {
		runs = make(map[int]int, len(candidates))
		for _, g := range candidates {
			if current := h.config.FactoryMeter.state.grants[g.Job]; current != nil {
				runs[g.Job] = current.Run
			}
		}
		if jobSpends, err = h.config.Store.FactoryRunSpends(runs); err != nil {
			return factoryLimit{}, err
		}
	}
	for _, g := range candidates {
		budget := g.BudgetUSD
		if budget <= 0 {
			budget = limits.JobBudgetUSD
		}
		if job.Cap > 0 && (budget <= 0 || job.Cap < budget) {
			budget = job.Cap
		}
		if jobs {
			spent := jobSpends[g.Job]
			run := runs[g.Job]
			if len(candidates) == 1 {
				run = job.MeterRun
				billed, gap, err := h.config.Store.FactoryRunSpend(g.Job, run)
				if err != nil {
					return factoryLimit{}, err
				}
				// Capture the gap before this charge can also appear on the job.
				jobOnly = max(0, factory.JobLifetimeSpent(job)-billed)
				spent = factory.HostedSpent(job, billed, gap)
			}
			consider(api.FactoryLimitJob, jobPool(g.Job, run), factoryJobSentence(g, budget), budget, spent)
		}
		if capUSD := limits.RepoCap(g.Repo); capUSD > 0 {
			spent, err := monthly(store.FactoryByRepo, g.Repo)
			if err != nil {
				return factoryLimit{}, err
			}
			consider(api.FactoryLimitRepo, "repo:"+strings.ToLower(g.Repo), fmt.Sprintf(factoryRepoWords, g.Repo, limitMoney(capUSD)), capUSD, spent)
		}
		if capUSD := limits.TeamCap(g.Team); capUSD > 0 {
			spent, err := monthly(store.FactoryByTeam, g.Team)
			if err != nil {
				return factoryLimit{}, err
			}
			consider(api.FactoryLimitTeam, "team:"+strings.ToLower(g.Team), fmt.Sprintf(factoryTeamWords, g.Team, limitMoney(capUSD)), capUSD, spent)
		}
	}
	if capUSD := limits.MonthlyCapUSD; capUSD > 0 {
		spent := 0.0
		rows, err := h.config.Store.FactoryTotals(since, store.FactoryByRepo, "")
		if err != nil {
			return factoryLimit{}, err
		}
		for _, row := range rows {
			spent += row.USD
		}
		consider(api.FactoryLimitOrg, "org", fmt.Sprintf(factoryOrgWords, limitMoney(capUSD)), capUSD, spent)
	}
	best.run, best.jobOnly = job.MeterRun, jobOnly
	best.pools = slices.Compact(slices.Sorted(slices.Values(pools)))
	return best, nil
}

// factoryJobSentence is the job limit's sentence: which job, its budget, and
// who can raise it or stop the job.
func factoryJobSentence(g api.FactoryModelGrant, budget float64) string {
	who := factoryJobStarter
	if g.StartedBy != "" {
		who = "@" + g.StartedBy
	}
	return fmt.Sprintf(factoryJobWords, g.Job, limitMoney(budget), who)
}

// factoryCompletion meters one Factory call. EVERY REFUSAL COMES BEFORE THE
// CALL: a limit already reached, or a quote that would pass what is left, is
// answered 402 with the limit's sentence and never reaches the provider.
func (h *Handler) factoryCompletion(w http.ResponseWriter, r *http.Request, service string, job int) {
	fc := h.config.FactoryMeter
	st := fc.state
	if h.config.Store == nil {
		writeHostedModelError(w, http.StatusServiceUnavailable, factoryLimitCheck)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, factoryModelBodyCap))
	if err != nil {
		writeHostedModelError(w, http.StatusRequestEntityTooLarge, factoryTooLarge)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	quote, _ := modelapi.Quote(body, fc.ModelPrice)
	now := h.clock()
	attr, candidates, capped := st.attribution(service, job, now)
	if capped != "" {
		writeHostedModelError(w, http.StatusPaymentRequired, capped)
		return
	}
	limit, release, err := h.factoryHold(candidates, quote)
	if err != nil {
		writeHostedModelError(w, http.StatusServiceUnavailable, factoryLimitCheck)
		return
	}
	if release == nil {
		h.factoryCapped(candidates, limit, quote)
		writeHostedModelError(w, http.StatusPaymentRequired, limit.words)
		return
	}
	defer release()
	attr.run, attr.jobOnly = limit.run, limit.jobOnly
	key := attr.key()
	entry, status, words := h.factoryAdmit(key, attr, limit, factoryPlaces(candidates))
	if entry == nil {
		writeHostedModelError(w, status, words)
		return
	}
	defer h.factoryRelease(key, entry)

	upstreamKey := fc.UpstreamKey
	if upstreamKey == "" {
		upstreamKey = h.orgModelKey()
	}
	if upstreamKey == "" && fc.Upstream != "" {
		upstreamKey = "keyless"
	}
	call := &factoryModelCall{key: upstreamKey}
	request := r.Clone(context.WithValue(r.Context(), factoryModelCallKey{}, call))
	request.URL.Path = modelapi.ChatURL("/v1")
	request.URL.RawPath = ""
	request.Header.Set("Authorization", "Bearer "+entry.server.API().Token)
	reply := &factoryModelWriter{ResponseWriter: w, call: call, refused: func() string {
		h.factoryCapped(candidates, limit, quote)
		return limit.words
	}}
	entry.server.Handler().ServeHTTP(reply, request)
}

// factoryHold quotes a call against the room left on every limit it counts
// toward, less the quotes of the calls still out, and holds its quote on each
// of them until release. It answers no release, with the binding limit, when
// a limit is already reached or the quote would pass what is left of one.
func (h *Handler) factoryHold(candidates []api.FactoryModelGrant, quote float64) (factoryLimit, func(), error) {
	st := h.config.FactoryMeter.state
	st.mu.Lock()
	defer st.mu.Unlock()
	var current *factoryGrant
	if len(candidates) == 1 {
		current = st.grants[candidates[0].Job]
		if current != nil {
			candidates[0].BudgetUSD = current.BudgetUSD
		}
	}
	limit, err := h.factoryRoom(candidates, st.held, true)
	limit.grant = current
	if err != nil {
		return factoryLimit{}, nil, err
	}
	if limit.set && (limit.room <= factoryDust || quote > limit.room+factoryDust) {
		return limit, nil, nil
	}
	for _, pool := range limit.pools {
		total := st.held[pool]
		total.calls++
		total.usd += quote
		st.held[pool] = total
	}
	return limit, func() {
		st.mu.Lock()
		defer st.mu.Unlock()
		for _, pool := range limit.pools {
			total := st.held[pool]
			total.calls--
			total.usd -= quote
			if total.calls == 0 {
				delete(st.held, pool)
			} else {
				st.held[pool] = total
			}
		}
	}, nil
}

type factoryModelCallKey struct{}

type factoryModelCall struct {
	key    string
	called bool
}

// factoryPlaces is how many calls one attribution may have in flight at once:
// one job's places, and for a service access that stands for several live
// jobs, every one of theirs. SWE-AF and PR-AF send all their builds' calls on
// one service access, so one job's places would hold an organization's whole
// fleet of builds to factoryModelInFlight calls at once.
func factoryPlaces(candidates []api.FactoryModelGrant) int {
	return factoryModelInFlight * max(1, len(candidates))
}

// factoryAdmit reserves one of places on the attribution's metered server,
// opening one when none is in flight. Calls of one attribution in flight
// together share one server and so share its reservations.
//
// EACH CALL SETS THE SERVER'S ROOM. A server stays open while any call is in
// flight, and a service access's server, carrying every live build's calls,
// may never be empty. Its ceiling is moved to this call's room on every
// admission (raised only, see [modelapi.Server.SetRoom]): kept at the room it
// opened with, it would refuse at a figure long past, and a refusal there
// pauses every live job the service stands for at a budget none of them
// reached.
func (h *Handler) factoryAdmit(key string, attr factoryAttribution, limit factoryLimit, places int) (*factoryModel, int, string) {
	st := h.config.FactoryMeter.state
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.closed {
		return nil, http.StatusServiceUnavailable, modelNotAnswer
	}
	room := 0.0
	if limit.set {
		room = limit.room
	}
	entry := st.models[key]
	if entry == nil {
		var err error
		if entry, err = h.openFactoryModel(room); err != nil {
			log.Print("factory model: could not open the local model server")
			return nil, http.StatusServiceUnavailable, modelNotAnswer
		}
		entry.call = attr
		st.models[key] = entry
	}
	if entry.inFlight >= places {
		return nil, http.StatusTooManyRequests, factoryBusy
	}
	if limit.set {
		entry.server.SetRoom(room)
	}
	entry.inFlight++
	return entry, 0, ""
}

// factoryRelease ends a call's place. The last call out closes the server, so
// the next call is quoted against the room left at that moment; closing waits
// for receipts still owed, so it runs on its own.
func (h *Handler) factoryRelease(key string, entry *factoryModel) {
	st := h.config.FactoryMeter.state
	st.mu.Lock()
	entry.inFlight--
	done := entry.inFlight == 0 && st.models[key] == entry
	if done {
		delete(st.models, key)
	}
	st.mu.Unlock()
	if done {
		go func() { _ = entry.server.Close() }()
	}
}

func (h *Handler) closeFactoryModels() {
	fc := h.config.FactoryMeter
	if fc == nil || fc.state == nil {
		return
	}
	st := fc.state
	st.mu.Lock()
	st.closed = true
	entries := make([]*factoryModel, 0, len(st.models))
	for key, entry := range st.models {
		entries = append(entries, entry)
		delete(st.models, key)
	}
	st.mu.Unlock()
	var closed sync.WaitGroup
	for _, entry := range entries {
		closed.Go(func() { _ = entry.server.Close() })
	}
	closed.Wait()
}

func (h *Handler) openFactoryModel(ceiling float64) (*factoryModel, error) {
	fc := h.config.FactoryMeter
	entry := &factoryModel{}
	server, err := modelapi.Open(modelapi.Config{
		Ceiling:    ceiling,
		ModelPrice: fc.ModelPrice,
		Role:       lanes.RoleLeafUnattended,
		Node:       "factory",
		CompleterFor: func(model string) modelapi.Completer {
			return hostedModelCompleter(func(ctx context.Context, messages []ai.Message, opts ...ai.Option) (*ai.Response, error) {
				call, ok := ctx.Value(factoryModelCallKey{}).(*factoryModelCall)
				if !ok || fc.CompleterFor == nil {
					return nil, errors.New(factoryModelEnded)
				}
				completer := fc.CompleterFor(fc.Upstream, call.key)(model)
				if completer == nil {
					return nil, errors.New(modelNotAnswer)
				}
				call.called = true
				return completer.CompleteWithMessages(ctx, messages, opts...)
			})
		},
		Bank: func(charge modelapi.Charge) {
			entry.mu.Lock()
			attr := entry.call
			entry.mu.Unlock()
			h.bookFactoryCall(attr, charge)
		},
		Unbilled: func(string) { log.Print("factory model: one call could not be priced") },
	})
	if err != nil {
		return nil, err
	}
	entry.server = server
	return entry, nil
}

// bookFactoryCall writes one charge into the Factory ledger at the provider's
// billed cost, with the quote it was admitted on, and caps the job's grant
// when the charge used the last of its budget.
func (h *Handler) bookFactoryCall(attr factoryAttribution, charge modelapi.Charge) {
	if charge.CostUSD == 0 && charge.TokensIn == 0 && charge.TokensOut == 0 {
		return
	}
	now := h.clock().UTC()
	var suffix [6]byte
	_, _ = rand.Read(suffix[:])
	g := attr.grant
	call := store.FactoryCall{At: now.Format(time.RFC3339Nano), Job: g.Job, Run: attr.run, JobOnly: attr.jobOnly, Step: g.Step, Repo: g.Repo, Role: g.Role,
		Model: charge.Model, StartedBy: g.StartedBy, Team: g.Team, Service: attr.service,
		TokensIn: charge.TokensIn, TokensOut: charge.TokensOut, Cached: charge.Cached,
		QuoteUSD: charge.Quote, CostUSD: charge.CostUSD, GenerationID: charge.GenerationID,
		Key: firstNonEmpty(charge.GenerationID, fmt.Sprintf("%d:%x", now.UnixNano(), suffix))}
	st := h.config.FactoryMeter.state
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := h.config.Store.AddFactoryCall(call); err != nil {
		log.Print("factory model: could not book a charge")
		return
	}
	if call.OverQuote() {
		log.Printf("factory model: job %d was billed $%.6f for a call quoted at $%.6f", g.Job, call.CostUSD, call.QuoteUSD)
	}
	// The call keeps its original attribution, but approval may have
	// refreshed the grant while the provider was answering.
	if current := st.grants[g.Job]; current != nil && current.capped == "" {
		grants := []api.FactoryModelGrant{current.FactoryModelGrant}
		if limit, err := h.factoryRoom(grants, nil, true); err == nil && limit.set && limit.room <= factoryDust {
			st.capLocked(grants, limit, 0)
		}
	}
}

// factoryCapped marks the grants a limit stopped, so the runner pauses those
// jobs and asks the person who started each one.
func (h *Handler) factoryCapped(grants []api.FactoryModelGrant, limit factoryLimit, quote float64) {
	st := h.config.FactoryMeter.state
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(grants) == 1 && limit.grant != st.grants[grants[0].Job] {
		return
	}
	st.capLocked(grants, limit, quote)
}

func (st *factoryMeterState) capLocked(grants []api.FactoryModelGrant, limit factoryLimit, quote float64) {
	for _, g := range grants {
		if row := st.grants[g.Job]; row != nil {
			row.quote = quote
			if row.capped == limit.words && row.limit == limit.kind {
				continue
			}
			row.capped, row.limit = limit.words, limit.kind
			if st.keep != nil {
				if err := st.keep.CapFactoryGrant(g.Job, limit.words, limit.kind); err != nil {
					log.Printf("factory model: job %d: could not keep why it was capped", g.Job)
				}
			}
		}
	}
}

// load reads back the grants kept before a restart; an expired one is ended.
func (st *factoryMeterState) load(now time.Time) {
	if st.keep == nil {
		return
	}
	rows, err := st.keep.FactoryGrants()
	if err != nil {
		log.Print("factory model: could not read the kept grants")
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, row := range rows {
		var g factoryGrant
		expires, terr := time.Parse(time.RFC3339Nano, row.Expires)
		if json.Unmarshal([]byte(row.Grant), &g) != nil || terr != nil || g.Job != row.Job || !now.Before(expires) {
			st.dropLocked(row.Job)
			continue
		}
		g.expires, g.capped, g.limit = expires, row.Capped, row.Limit
		st.grants[g.Job] = &g
		for _, hash := range row.Tokens {
			if git, ok := strings.CutPrefix(hash, factoryGitHashMark); ok {
				st.gitToks[git] = g.Job
				continue
			}
			st.tokens[hash] = g.Job
		}
	}
}

// factoryModelWriter puts the door's own sentence on a refusal at the ceiling,
// and keeps the provider key out of anything an answer echoes.
type factoryModelWriter struct {
	http.ResponseWriter
	call     *factoryModelCall
	refused  func() string
	replaced bool
}

func (w *factoryModelWriter) WriteHeader(status int) {
	switch {
	case status == http.StatusPaymentRequired && !w.call.called:
		w.replaced = true
		writeHostedModelError(w.ResponseWriter, status, w.refused())
	case status == http.StatusTooManyRequests && w.Header().Get(modelapi.HeldHeader) != "":
		w.replaced = true
		w.Header().Del(modelapi.HeldHeader)
		w.Header().Set("Retry-After", "2")
		writeHostedModelError(w.ResponseWriter, status, factoryBusy)
	default:
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *factoryModelWriter) Write(p []byte) (int, error) {
	if w.replaced {
		return len(p), nil
	}
	data := p
	if len(p) != 0 && p[0] == '{' && w.call.key != "" && w.call.key != "keyless" {
		data = scrubHostedModelKey(p, w.call.key)
	}
	n, err := w.ResponseWriter.Write(data)
	if n == len(data) {
		return len(p), err
	}
	return min(n, len(p)), err
}

func (w *factoryModelWriter) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }

// factoryModels lists the upstream's models for a service that asks.
func (h *Handler) factoryModels(w http.ResponseWriter, r *http.Request, rest string) {
	fc := h.config.FactoryMeter
	if fc.state.upstream == nil {
		modelRefuse(w, http.StatusBadGateway, modelNotAnswer)
		return
	}
	key := fc.UpstreamKey
	if key == "" {
		key = h.orgModelKey()
	}
	(&httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Path = "/" + rest
			pr.Out.URL.RawPath = ""
			pr.SetURL(fc.state.upstream)
			hostedStripIdentity(pr.Out.Header)
			if key != "" {
				pr.Out.Header.Set("Authorization", "Bearer "+key)
			}
		},
		Transport: fc.state.proxy,
		ErrorLog:  log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			modelRefuse(w, http.StatusBadGateway, modelNotAnswer)
		},
	}).ServeHTTP(w, r)
}

// factoryGrants is the runner's door to grants: register (POST), read
// (GET /{job}) and end (DELETE /{job}).
func (h *Handler) factoryGrants(w http.ResponseWriter, r *http.Request) {
	st := h.config.FactoryMeter.state
	if r.URL.Path == api.FactoryCapCheckPath {
		h.factoryCapCheck(w, r)
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, api.FactoryModelAccessPath), "/")
	if rest == "" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeHostedModelError(w, http.StatusMethodNotAllowed, factoryBadGrant)
			return
		}
		var g api.FactoryModelGrant
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, factoryAccessBodyCap)).Decode(&g); err != nil || !validFactoryGrant(&g) {
			writeHostedModelError(w, http.StatusBadRequest, factoryBadGrant)
			return
		}
		access, err := st.register(g, h.clock())
		if err != nil {
			writeHostedModelError(w, http.StatusServiceUnavailable, factoryLimitCheck)
			return
		}
		access.ModelURL = firstNonEmpty(h.config.FactoryMeter.ModelURL, api.FactoryModelPath)
		writeJSONBody(w, http.StatusOK, access)
		return
	}
	var job int
	if _, err := fmt.Sscan(rest, &job); err != nil || job <= 0 || fmt.Sprint(job) != rest {
		writeHostedModelError(w, http.StatusNotFound, factoryNoSuchGrant)
		return
	}
	switch r.Method {
	case http.MethodGet:
		st.mu.Lock()
		g := st.grants[job]
		var state api.FactoryModelGrantState
		if g != nil {
			state = api.FactoryModelGrantState{Job: job, State: api.FactoryGrantOpen, Words: g.capped, Limit: g.limit, BudgetUSD: g.BudgetUSD, QuoteUSD: g.quote}
			if g.capped != "" {
				state.State = api.FactoryGrantCapped
			}
		}
		st.mu.Unlock()
		if g == nil {
			writeHostedModelError(w, http.StatusNotFound, factoryNoSuchGrant)
			return
		}
		calls, err := h.config.Store.FactoryJobCalls(job)
		policy, perr := h.config.Store.OrgPolicy()
		if err != nil || perr != nil {
			writeHostedModelError(w, http.StatusServiceUnavailable, factoryLimitCheck)
			return
		}
		for _, c := range calls {
			if c.Run != g.Run {
				continue
			}
			state.SpentUSD += c.CostUSD
			if c.Service != FactoryRunner {
				state.NodeSpentUSD += c.CostUSD
			}
		}
		if state.BudgetUSD <= 0 {
			state.BudgetUSD = policy.Factory.JobBudgetUSD
		}
		writeJSONBody(w, http.StatusOK, state)
	case http.MethodDelete:
		st.end(job)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, DELETE")
		writeHostedModelError(w, http.StatusMethodNotAllowed, factoryNoSuchGrant)
	}
}

// factoryCapCheck is POST /v1/factory/model-access/check: whether the repo,
// team and organization caps that count the grant leave room for the quote,
// less the quotes of the calls still out. It holds nothing. A yes at a cap
// runs the step again only when this answers open.
func (h *Handler) factoryCapCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeHostedModelError(w, http.StatusMethodNotAllowed, factoryBadGrant)
		return
	}
	var body api.FactoryCapCheck
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, factoryAccessBodyCap)).Decode(&body); err != nil ||
		!validFactoryGrant(&body.Grant) || body.QuoteUSD < 0 || body.QuoteUSD != body.QuoteUSD {
		writeHostedModelError(w, http.StatusBadRequest, factoryBadGrant)
		return
	}
	st := h.config.FactoryMeter.state
	st.mu.Lock()
	limit, err := h.factoryRoom([]api.FactoryModelGrant{body.Grant}, st.held, false)
	st.mu.Unlock()
	if err != nil {
		writeHostedModelError(w, http.StatusServiceUnavailable, factoryLimitCheck)
		return
	}
	state := api.FactoryModelGrantState{Job: body.Grant.Job, State: api.FactoryGrantOpen, QuoteUSD: body.QuoteUSD}
	if limit.set && (limit.room <= factoryDust || body.QuoteUSD > limit.room+factoryDust) {
		state.State, state.Words, state.Limit = api.FactoryGrantCapped, limit.words, limit.kind
	}
	writeJSONBody(w, http.StatusOK, state)
}

func writeJSONBody(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func validFactoryGrant(g *api.FactoryModelGrant) bool {
	g.Role = strings.ToLower(strings.TrimSpace(g.Role))
	if g.Role == "" {
		g.Role = "worker"
	}
	g.StartedBy = factory.NormalizeHandle(g.StartedBy)
	g.Repo, g.Team, g.Step = strings.TrimSpace(g.Repo), strings.TrimSpace(g.Team), strings.TrimSpace(g.Step)
	return g.Job > 0 && (g.Role == "worker" || g.Role == "planner" || g.Role == "checker") &&
		!(g.BudgetUSD < 0 || g.BudgetUSD > 1_000_000 || g.BudgetUSD != g.BudgetUSD)
}

// register opens, or registers again, a job's grant and mints a job access
// for it. Registering again replaces what the grant says (a new step, a raised
// budget), opens a capped grant, and keeps earlier accesses of the job working
// until the grant ends. Only hashes of accesses are kept.
func (st *factoryMeterState) register(g api.FactoryModelGrant, now time.Time) (api.FactoryModelAccess, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return api.FactoryModelAccess{}, err
	}
	token := factoryJobTokenPrefix + base64.RawURLEncoding.EncodeToString(raw[:])
	if _, err := rand.Read(raw[:]); err != nil {
		return api.FactoryModelAccess{}, err
	}
	gitToken := factoryGitTokenPrefix + base64.RawURLEncoding.EncodeToString(raw[:])
	expires := now.Add(factoryGrantTTL)
	st.mu.Lock()
	defer st.mu.Unlock()
	// The runner opening a job for its own calls alone never narrows or
	// reopens access the door holds: a step's stays its node's, and a capped
	// job stays paused until a step registers it again or a retry is approved.
	if held := st.grants[g.Job]; held != nil && now.Before(held.expires) && slices.Equal(g.Services, []string{FactoryRunner}) {
		return api.FactoryModelAccess{Job: g.Job, ExpiresAt: held.expires.UTC().Format(time.RFC3339), BudgetUSD: held.BudgetUSD}, nil
	}
	row := factoryGrant{FactoryModelGrant: g, expires: expires}
	if st.keep != nil {
		it, _, err := st.keep.GetReadOnly(g.Job)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return api.FactoryModelAccess{}, err
		}
		row.Run = it.MeterRun
	}
	if err := st.saveLocked(row, bearerHash(token), factoryGitHashMark+bearerHash(gitToken)); err != nil {
		return api.FactoryModelAccess{}, err
	}
	st.tokens[bearerHash(token)] = g.Job
	st.gitToks[bearerHash(gitToken)] = g.Job
	for job, row := range st.grants {
		if !now.Before(row.expires) {
			st.dropLocked(job)
		}
	}
	return api.FactoryModelAccess{Job: g.Job, Token: token, GitToken: gitToken, ExpiresAt: expires.UTC().Format(time.RFC3339), BudgetUSD: g.BudgetUSD}, nil
}

func (st *factoryMeterState) saveLocked(g factoryGrant, hashes ...string) error {
	if st.keep != nil {
		body, err := json.Marshal(g)
		if err != nil {
			return err
		}
		if err := st.keep.SaveFactoryGrant(store.FactoryGrantRow{Job: g.Job, Grant: string(body),
			Expires: g.expires.UTC().Format(time.RFC3339Nano), Capped: g.capped, Limit: g.limit}, hashes...); err != nil {
			return err
		}
	}
	st.grants[g.Job] = &g
	return nil
}

// Older runners cache registration across leases. Open only runner access
// for the new lease, without reviving any previous node or git access.
func (st *factoryMeterState) openRunner(it factory.Item, now time.Time) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if g := st.grants[it.ID]; g != nil {
		if now.Before(g.expires) {
			return nil
		}
		st.dropLocked(it.ID)
	}
	g := api.FactoryModelGrant{Job: it.ID, Role: "worker", Repo: it.Repo, StartedBy: factory.SpendPerson(it),
		Team: it.Product, Services: []string{FactoryRunner}, BudgetUSD: it.Cap}
	return st.saveLocked(factoryGrant{FactoryModelGrant: g, Run: it.MeterRun, expires: now.Add(factoryGrantTTL)})
}

func (st *factoryMeterState) budgetLocked(job int, budget float64) error {
	current := st.grants[job]
	if current == nil {
		return nil
	}
	g := *current
	if budget > g.BudgetUSD && g.limit == api.FactoryLimitJob {
		g.capped, g.limit, g.quote = "", "", 0
	}
	g.BudgetUSD = budget
	return st.saveLocked(g)
}

func (st *factoryMeterState) end(job int) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.dropLocked(job)
}

func (st *factoryMeterState) dropLocked(job int) {
	if st.keep != nil {
		if err := st.keep.DropFactoryGrant(job); err != nil {
			log.Printf("factory model: job %d: could not end its kept grant", job)
		}
	}
	delete(st.grants, job)
	for hash, owner := range st.gitToks {
		if owner == job {
			delete(st.gitToks, hash)
		}
	}
	for hash, owner := range st.tokens {
		if owner == job {
			delete(st.tokens, hash)
		}
	}
}

// ── THE READ SIDE ──────────────────────────────────────────────────────────

// factoryViewer is who reads Factory spend: an administrator (the operator or
// a member named one) reads all of it, anyone else only the jobs they
// started. Who is an administrator is the one rule every organization-wide
// spend read asks (spend_readers.go).
func (h *Handler) factoryViewer(w http.ResponseWriter, r *http.Request) (handle string, admin, ok bool) {
	if h.config.Store == nil {
		h.fail(w, http.StatusServiceUnavailable, factoryLimitCheck)
		return "", false, false
	}
	if h.readsOrgSpend(r) {
		return "", true, true
	}
	handle, err := h.callerHandle(r)
	if handle = factory.NormalizeHandle(handle); err != nil || handle == "" {
		h.fail(w, http.StatusUnauthorized, "Sign in to read Factory spend.")
		return "", false, false
	}
	return handle, false, true
}

func (h *Handler) factoryWindow(w http.ResponseWriter, r *http.Request) (window, since string, ok bool) {
	switch window = firstNonEmpty(r.URL.Query().Get("window"), api.FactoryWindowMonth); window {
	case api.FactoryWindowMonth:
		return window, monthStart(h.clock()), true
	case api.FactoryWindow30d:
		return window, h.clock().UTC().Add(-30 * 24 * time.Hour).Format(time.RFC3339Nano), true
	}
	h.fail(w, http.StatusBadRequest, "window is month or 30d")
	return "", "", false
}

func factoryScope(admin bool) string {
	if admin {
		return "all"
	}
	return "mine"
}

func factoryRows(totals []store.FactoryTotal) []api.FactorySpendRow {
	rows := make([]api.FactorySpendRow, 0, len(totals))
	for _, t := range totals {
		rows = append(rows, api.FactorySpendRow{Key: t.Key, USD: t.USD, QuoteUSD: t.QuoteUSD, Calls: t.Calls, OverQuote: t.OverQuote})
	}
	return rows
}

// ── WHICH REPOSITORIES A FACTORY SPEND ANSWER NAMES ────────────────────────
//
// READING EVERYONE'S MONEY IS NOT READING EVERYONE'S REPOSITORIES. A member
// named an administrator reads all of the Factory's spend: every total, every
// person, team and job. A repository they could not open is still not theirs
// to learn of through the ledger, by the rule the month's spending by person
// (org_spend_ledger.go) and the report by repository (spend_repos.go) already
// keep. So for them a repository is named only when they could open it (the
// queue's rule, [Handler.repoAccess]) or a job of their own ran in it; the
// spend of every other repository is one row with an empty key, inside the
// same total, and such a job's page leaves `repo` off.
//
// THE OPERATOR'S ANSWERS ARE UNCHANGED, as the Factory ledger was written, and
// so are a member's, which hold only the jobs they started.

// factoryRepoNames answers which of repos this caller's Factory spend answer
// may name. own lists the repositories their own jobs ran in, read only when
// it is needed. It has already answered when ok is false.
func (h *Handler) factoryRepoNames(w http.ResponseWriter, r *http.Request, admin bool, own func() ([]string, error), repos []string) (names func(string) bool, ok bool) {
	everything := func(string) bool { return true }
	if !admin || h.isOperator(r) {
		return everything, true
	}
	allow, filter := h.repoAccess(r, repos)
	if h.authFailed(w, r) {
		return nil, false
	}
	if !filter {
		return everything, true
	}
	mine := map[string]bool{}
	if slices.ContainsFunc(repos, func(repo string) bool { return !allow[strings.ToLower(strings.TrimSpace(repo))] }) {
		theirs, err := own()
		if err != nil {
			h.fail(w, http.StatusServiceUnavailable, factoryLimitCheck)
			return nil, false
		}
		for _, repo := range theirs {
			mine[repo] = true
		}
	}
	return func(repo string) bool {
		return repo != "" && (allow[strings.ToLower(strings.TrimSpace(repo))] || mine[repo])
	}, true
}

// factoryReposNamed is rows by repository as this caller may read them: the
// rows of repositories the answer may not name are added into one row with an
// empty key, placed where its spend puts it. It has already answered when ok
// is false.
func (h *Handler) factoryReposNamed(w http.ResponseWriter, r *http.Request, admin bool, since string, rows []api.FactorySpendRow) ([]api.FactorySpendRow, bool) {
	repos := make([]string, 0, len(rows))
	for _, row := range rows {
		repos = append(repos, row.Key)
	}
	names, ok := h.factoryRepoNames(w, r, admin, func() ([]string, error) {
		me, err := h.callerHandle(r)
		if me = factory.NormalizeHandle(me); err != nil || me == "" {
			return nil, nil
		}
		totals, err := h.config.Store.FactoryTotals(since, store.FactoryByRepo, me)
		var mine []string
		for _, t := range totals {
			mine = append(mine, t.Key)
		}
		return mine, err
	}, repos)
	if !ok {
		return nil, false
	}
	kept := make([]api.FactorySpendRow, 0, len(rows))
	var rest api.FactorySpendRow
	folded := false
	for _, row := range rows {
		if names(row.Key) {
			kept = append(kept, row)
			continue
		}
		folded = true
		rest.USD += row.USD
		rest.QuoteUSD += row.QuoteUSD
		rest.Calls += row.Calls
		rest.OverQuote += row.OverQuote
	}
	if !folded {
		return rows, true
	}
	kept = append(kept, rest)
	// The store's own order: the biggest spender first, then by key.
	slices.SortStableFunc(kept, func(a, b api.FactorySpendRow) int { return mostFirst(a.USD, b.USD, a.Key, b.Key) })
	return kept, true
}

// factorySpend is GET /v1/factory/spend?by=job|repo|person|team&window=month|30d.
func (h *Handler) factorySpend(w http.ResponseWriter, r *http.Request) {
	handle, admin, ok := h.factoryViewer(w, r)
	if !ok {
		return
	}
	window, since, ok := h.factoryWindow(w, r)
	if !ok {
		return
	}
	by := store.FactoryGroup(firstNonEmpty(r.URL.Query().Get("by"), string(store.FactoryByJob)))
	totals, err := h.config.Store.FactoryTotals(since, by, handle)
	if err != nil {
		h.fail(w, http.StatusBadRequest, "by is job, repo, person or team")
		return
	}
	rows := factoryRows(totals)
	if by == store.FactoryByRepo {
		if rows, ok = h.factoryReposNamed(w, r, admin, since, rows); !ok {
			return
		}
	}
	out := api.FactorySpend{By: string(by), Window: window, Since: since, Scope: factoryScope(admin), Rows: rows}
	for _, row := range out.Rows {
		out.USD += row.USD
	}
	h.write(w, http.StatusOK, out)
}

// factoryJobSpend is GET /v1/factory/spend/jobs/{job}: the job's quote against
// what the provider billed, call by call. Someone else's job is answered as a
// job with no Factory spend.
func (h *Handler) factoryJobSpend(w http.ResponseWriter, r *http.Request) {
	handle, admin, ok := h.factoryViewer(w, r)
	if !ok {
		return
	}
	var job int
	if _, err := fmt.Sscan(r.PathValue("job"), &job); err != nil || job <= 0 {
		h.fail(w, http.StatusNotFound, "That job has no Factory spend.")
		return
	}
	calls, err := h.config.Store.FactoryJobCalls(job)
	if err == nil && !admin {
		// A job started again by someone else holds their calls too: a member
		// reads only the calls made on their own starts (spend_readers.go).
		calls = slices.DeleteFunc(calls, func(c store.FactoryCall) bool { return factory.NormalizeHandle(c.StartedBy) != handle })
	}
	if err != nil || len(calls) == 0 {
		h.fail(w, http.StatusNotFound, "That job has no Factory spend.")
		return
	}
	out := api.FactoryJobSpend{Job: job, Repo: calls[0].Repo, StartedBy: calls[0].StartedBy, Team: calls[0].Team, Calls: []api.FactoryCall{}}
	// The page of someone else's job names its repository only to a reader
	// who could open it (factoryRepoNames).
	if names, ok := h.factoryRepoNames(w, r, admin, func() ([]string, error) {
		if me, err := h.callerHandle(r); err == nil && factory.NormalizeHandle(me) == factory.NormalizeHandle(calls[0].StartedBy) {
			return []string{calls[0].Repo}, nil
		}
		return nil, nil
	}, []string{calls[0].Repo}); !ok {
		return
	} else if !names(calls[0].Repo) {
		out.Repo = ""
	}
	for _, c := range calls {
		out.USD += c.CostUSD
		out.QuoteUSD += c.QuoteUSD
		if c.OverQuote() {
			out.OverQuote++
		}
		out.Calls = append(out.Calls, api.FactoryCall{At: c.At, Step: c.Step, Role: c.Role, Model: c.Model, Service: c.Service,
			TokensIn: c.TokensIn, TokensOut: c.TokensOut, Cached: c.Cached, QuoteUSD: c.QuoteUSD, USD: c.CostUSD,
			OverQuote: c.OverQuote(), GenerationID: c.GenerationID})
	}
	h.write(w, http.StatusOK, out)
}

// factoryTopSpend is GET /v1/factory/spend/top?window=…: the biggest spenders
// by job, repo, person and team.
func (h *Handler) factoryTopSpend(w http.ResponseWriter, r *http.Request) {
	handle, admin, ok := h.factoryViewer(w, r)
	if !ok {
		return
	}
	window, since, ok := h.factoryWindow(w, r)
	if !ok {
		return
	}
	out := api.FactoryTopSpend{Window: window, Since: since, Scope: factoryScope(admin)}
	for _, part := range []struct {
		by   store.FactoryGroup
		into *[]api.FactorySpendRow
	}{{store.FactoryByJob, &out.Jobs}, {store.FactoryByRepo, &out.Repos}, {store.FactoryByPerson, &out.People}, {store.FactoryByTeam, &out.Teams}} {
		totals, err := h.config.Store.FactoryTotals(since, part.by, handle)
		if err != nil {
			h.fail(w, http.StatusServiceUnavailable, factoryLimitCheck)
			return
		}
		rows := factoryRows(totals)
		if part.by == store.FactoryByRepo {
			if rows, ok = h.factoryReposNamed(w, r, admin, since, rows); !ok {
				return
			}
		}
		*part.into = rows[:min(len(rows), factoryTopLimit)]
	}
	h.write(w, http.StatusOK, out)
}
