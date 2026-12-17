package serve

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

const workerPollLimit = 30 * time.Second

// workerPollEvery is how often an open pull looks when the factory root has
// no filesystem watch (the user's inotify instances are spent, say), and so
// only a timed look can see a job arrive within the wait. Every runner slot
// holds a pull open and a look reads every job, so a second keeps an idle
// machine cool; a job queued meanwhile waits at most that long.
const workerPollEvery = time.Second

// presenceSaveEvery limits heartbeat writes under ordinary settings. A
// request saves sooner when its persisted beat reaches half the offline
// timeout, so a restart cannot mistake recently heard runners for silence.
const presenceSaveEvery = 15 * time.Second

type workerService struct {
	githubAccess func() (map[string]bool, error)
	st           *store.Store
	desk         *lease.Desk
	err          error
	now          func() time.Time
	wait         time.Duration
	mu           sync.RWMutex
	credentials  map[[32]byte]registeredWorker
	// idle is each worker's last look that found nothing, by the floor it
	// read ([Handler.idleFloor]): a pull on the same floor looks no again.
	idle   map[string]idleLook
	idleMu sync.Mutex
	// savedAt is when the registry was last written, and sweptAt when a pull
	// last looked for a restarted runner's rows ([Handler.sweepQuietRunners]).
	savedAt, sweptAt time.Time

	// savedFile is when the runner file last took a heartbeat. One stamp
	// covers every row, so a burst of idle pulls writes the file once.
	savedFile time.Time
}

// heardSaveEvery is how stale the saved registry's Last may grow. A WORKER'S
// PRESENCE IS KEPT IN MEMORY AND SAVED AT MOST THIS OFTEN: every request a
// worker makes moves its Last, and saving the registry on each one rewrote it
// every few seconds on an idle machine (fifteen slots each re-pulling), which
// moved the floor folder that every open step chat keyed its stop check on.
// The page reads the rows in memory; the saved Last only has to outlive a
// restart, well inside [lease.OfflineAfter].
const heardSaveEvery = presenceSaveEvery

// registeredWorker retains the machine beside its identity without putting
// bearer secrets into the floor's public facts. Last is the last request
// that proved this process is still there: an attach, a pull in progress,
// or a lease heartbeat.
type registeredWorker struct {
	Kind  string
	Slots int
	// LiveCapacity is what the worker said about itself at attach; false for
	// any worker that predates the field.
	LiveCapacity bool
	// Attached is when this credential was issued. Unlike Last it is never
	// moved by presence or heartbeat, so it alone says which attach is the
	// newest for a machine (see newestAttestationLocked). Zero on a row saved
	// before the field existed.
	Attached  time.Time
	Checkouts []api.Checkout
	Asleep    bool
	// Needs is what the worker said at attach it lacks before a step can run
	// ([api.WorkerAttach.Needs]); a new attach replaces it.
	Needs string
	Name  string
	OS    string
	// Cores is the machine's CPU cores as the worker said at attach; zero
	// when it did not say.
	Cores int
	// Model is the one model the worker said its steps run on; "" when it
	// routes each role itself.
	Model   string
	Version string
	Last    time.Time
	Worker  lease.Worker
	// Org is a runner its operator made the organization's (runnerOrg); a
	// new attach of the same person's same computer keeps it.
	Org bool
	// ParentSession is a hash. Legacy and CLI registrations can omit it.
	ParentSession string `json:"parent_session,omitempty"`
	// persistedLast is the heartbeat last saved to disk.
	persistedLast time.Time
}

type workerKey struct{}

func (h *Handler) workerRoutes() {
	now := h.config.LeaseOptions.Now
	if now == nil {
		now = time.Now
	}
	wait := h.config.PullWait
	if wait <= 0 || wait > workerPollLimit {
		wait = workerPollLimit
	}
	svc := &workerService{githubAccess: h.runnerGitHubAccess, st: h.config.Store, now: now, wait: wait, credentials: map[[32]byte]registeredWorker{}}
	if svc.st != nil {
		opts := h.config.LeaseOptions
		if opts.Record == nil {
			opts.Record = h.config.Record
		}
		svc.desk, svc.err = lease.Open(svc.st, opts)
	}
	if svc.err == nil {
		svc.err = svc.loadRegistry()
	}
	h.workers = svc
	h.markPassiveReadWithCredential(http.MethodGet, api.RunnerSessionPath, h.runnerSessionCredential)
	h.read(api.RunnerSessionPath, h.runnerSession)
	h.route(api.RunnerReleasePath, map[string]http.HandlerFunc{http.MethodPost: h.releasePersonalRunner})
	h.route("/v1/workers/attach", map[string]http.HandlerFunc{http.MethodPost: h.attachWorker})
	h.read("/v1/workers/pull", h.pullWorker)
	h.route("/v1/workers/leases/{lease}/stop-after-step", map[string]http.HandlerFunc{http.MethodGet: h.workerStopAfterStep})
	h.route("/v1/workers/leases/{lease}/publish-check", map[string]http.HandlerFunc{http.MethodGet: h.workerPublishCheck})
	h.route("/v1/workers/leases/{lease}/heartbeat", map[string]http.HandlerFunc{http.MethodPost: h.heartbeatWorker})
	h.route("/v1/workers/leases/{lease}/report", map[string]http.HandlerFunc{http.MethodPost: h.reportWorker})
	h.route("/v1/workers/leases/{lease}/claim-files/{file}", map[string]http.HandlerFunc{http.MethodPut: h.putWorkerClaimFile})
	h.route("/v1/workers/leases/{lease}/done", map[string]http.HandlerFunc{http.MethodPost: h.doneWorker})
	h.route("/v1/workers/leases/{lease}/handback", map[string]http.HandlerFunc{http.MethodPost: h.handBackWorker})
	h.route("/v1/workers/recover/{id}", map[string]http.HandlerFunc{http.MethodPost: h.recoverWorkerReport, http.MethodGet: h.workerRecoveryStatus})
}

func workerPath(path string) bool {
	return (strings.HasPrefix(path, "/v1/workers/") && path != "/v1/workers/attach") ||
		strings.HasPrefix(path, "/v1/runners/leases/") || strings.HasPrefix(path, "/v1/runners/recover/") || path == "/v1/runners/pull" || path == "/v1/runners/presence" || path == "/v1/runner/self"
}

// attachLocal is whether a runner registration may lean on the server's own
// computer: the request comes from it and the host trusts it (loopback_trust,
// on for a solo factory and off for a team one), or it is the app's private
// listener, where the host token is the credential anyway. A team factory with
// the setting off asks every runner for a runner credential, the same one a
// remote runner uses: the host's access token, or a signed-in person's session.
func (h *Handler) attachLocal(r *http.Request) bool {
	return loopbackRequest(r) && (h.config.ServedBy == "app" || h.loopbackTrusted())
}

func bearer(r *http.Request) string {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	parts := strings.Fields(values[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

// Worker credentials grant only execution endpoints. Loopback and the floor
// access token never replace proof of which machine holds the lease.
func (h *Handler) authorizeWorker(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	h.workers.mu.RLock()
	worker, ok := h.workers.credentials[sha256.Sum256([]byte(bearer(r)))]
	h.workers.mu.RUnlock()
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="factory worker"`)
		h.fail(w, http.StatusUnauthorized, "a bearer worker credential is required")
		return r, false
	}
	if h.workerSessionRefused(w, h.withWorkerSession(worker, nil)) {
		return r, false
	}
	// Heard after the lock is released: heard takes the write lock, and
	// holding the read lock across it would deadlock.
	if strings.HasSuffix(r.URL.Path, "/pull") {
		// Include pre-handler settlement in the heartbeat budget.
		worker.Worker.PullDeadline = time.Now().Add(h.workers.wait)
	}
	h.workers.heard(worker.Worker.ID, h.workers.now())
	return r.WithContext(context.WithValue(r.Context(), workerKey{}, worker.Worker)), true
}

// heard moves a worker's last heartbeat forward. A clock that went backwards
// does not erase a newer beat.
func (s *workerService) heard(id string, at time.Time) {
	if s == nil || id == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, row := range s.credentials {
		if row.Worker.ID != id || !at.After(row.Last) {
			continue
		}
		row.Last = at
		s.credentials[key] = row
		// THE FILE WAKES EVERY WAITER when the watch is paying attention
		// to it. Last is what this process answers presence from, so it
		// moves on every request. One write per interval records every
		// row's heartbeat together.
		if s.savedFile.IsZero() || !at.Before(s.savedFile.Add(presenceSaveEvery)) || s.presenceDue(row.persistedLast, at) {
			if err := s.saveRegistry(); err != nil {
				s.err = err
			} else {
				s.savedFile = at
			}
		}
		return
	}
}

// Persistence follows the configured silence window as well as the ordinary
// write throttle, so a different slot's write cannot hide an old saved beat.
func (s *workerService) presenceDue(saved, at time.Time) bool {
	// A long poll often outlasts the ordinary save interval. A shorter
	// configured timeout cannot change the decision in that case.
	if !at.Before(saved.Add(presenceSaveEvery)) {
		return true
	}
	timeout := lease.OfflineAfter
	if s.st != nil {
		if settings, err := s.st.RunnerSettings(); err == nil {
			timeout = time.Duration(settings.RunnerTimeoutSeconds) * time.Second
		}
	}
	return !at.Before(saved.Add(timeout / 2))
}

func requestWorker(r *http.Request) lease.Worker {
	return r.Context().Value(workerKey{}).(lease.Worker)
}

func (h *Handler) workerReady(w http.ResponseWriter) bool {
	h.workers.mu.RLock()
	err := h.workers.err
	h.workers.mu.RUnlock()
	if err != nil {
		h.failed(w, err)
		return false
	}
	return h.requireVerb(w, h.workers.desk != nil)
}

func secret() (string, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}

func (h *Handler) attachWorker(w http.ResponseWriter, r *http.Request) {
	if !h.workerReady(w) {
		return
	}
	var body api.WorkerAttach
	if !h.decode(w, r, &body, false) {
		return
	}
	// Current workers attest in a header so a factory that predates the field
	// never sees an unknown JSON key; the body field stays for direct callers.
	if r.Header.Get(api.LiveCapacityHeader) == api.LiveCapacityHeaderValue {
		body.LiveCapacity = true
	}
	if cores, err := strconv.Atoi(r.Header.Get(api.WorkerCoresHeader)); err == nil && cores > 0 && cores <= 4096 {
		body.Cores = cores
	}
	if slot, err := strconv.Atoi(r.Header.Get(api.WorkerSlotHeader)); err == nil && body.Slot == 0 {
		body.Slot = slot
	}
	if body.Runner != "" {
		body.Machine = body.Runner
	}
	if body.Owner != "" {
		body.Handle = body.Owner
	}
	if body.Kind == "" {
		body.Kind = api.RunnerCI
		if body.OS == "darwin" {
			body.Kind = api.RunnerMac
		}
	}
	if body.Slots == 0 {
		body.Slots = api.DefaultRunnerSlots
	}
	// A worker pinned above the ceiling by an old environment variable is
	// clamped, not refused: it must still attach and run what it can.
	body.Slots = min(body.Slots, api.MaxRunnerSlots)
	if body.Slots < 1 || (body.Kind != api.RunnerCI && body.Kind != api.RunnerMac && body.Kind != api.RunnerThisMac) {
		h.fail(w, http.StatusUnprocessableEntity, "runner requires kind this_mac, mac or ci and positive slots")
		return
	}
	body.Name, body.Handle = strings.TrimSpace(body.Name), factory.NormalizeHandle(body.Handle)
	// THE ORGANIZATION'S SERVER RUNNER attaches with the runner's service
	// access under its own service identity, whatever handle it sends, and
	// never with a person's sign-in (server_runner.go).
	server := h.serverRunnerAttach(r)
	if server {
		body.Handle, body.TakesUnassigned = factory.ServerRunnerHandle, nil
		r.Header.Del(api.WorkerBindSessionHeader)
	} else if body.Handle == factory.ServerRunnerHandle {
		h.fail(w, http.StatusForbidden, "only the organization's server runner attaches under that name")
		return
	}
	if !server && h.mode() == api.FactoryTeam && h.config.OrganizationRunnersOnly {
		h.fail(w, http.StatusForbidden, "this organization only allows organization runners")
		return
	}
	local := h.attachLocal(r)
	session, signedIn := h.credential(r)
	parent := ""
	if r.Header.Get(api.WorkerBindSessionHeader) == "1" {
		parent = sessionHash(bearer(r))
		identity := registeredWorker{ParentSession: parent, Worker: lease.Worker{Handle: profileHandle(session)}}
		if bearer(r) == "" || !signedIn {
			h.fail(w, http.StatusUnauthorized, "a live person session is required to attach this runner")
			return
		}
		if h.workerSessionRefused(w, h.withWorkerSession(identity, nil)) {
			return
		}
	}
	if h.mode() == api.FactoryTeam && !server && !local && !h.floorToken(bearer(r)) && (!signedIn || session.profile == nil) {
		h.fail(w, http.StatusForbidden, "Sign in with GitHub through an access link")
		return
	}
	if !server && signedIn && session.profile != nil {
		if body.Handle != "" && body.Handle != session.profile.Handle {
			h.fail(w, http.StatusForbidden, "worker handle must match the signed-in caller")
			return
		}
		body.Handle = session.profile.Handle
	}
	if body.Handle == "" {
		if !local {
			h.fail(w, http.StatusUnprocessableEntity, "worker attach requires a handle")
			return
		}
		// Only a worker on this machine, and only where the host trusts its own
		// computer (loopback_trust), may use the factory's person when it has no
		// forge login; an access token never supplies that identity.
		handle, err := h.seam.PersonHandle(r.Context())
		if h.failed(w, err) {
			return
		}
		// A PERSONAL FACTORY RUNS WITHOUT GITHUB. With no forge login its one
		// runner on this machine attaches under the reserved local name, which
		// is never a forge identity, so a folder job (which needs no GitHub)
		// runs. A team factory never does this: its runners are people.
		if handle == "" && h.mode() == api.FactorySolo {
			handle = factory.LocalRunnerHandle
		}
		body.Handle = handle
	}
	if body.Name == "" || body.Handle == "" {
		h.fail(w, http.StatusUnprocessableEntity, "worker attach requires name and handle")
		return
	}
	id, err := secret()
	if h.failed(w, err) {
		return
	}
	credential, err := secret()
	if h.failed(w, err) {
		return
	}
	body.Machine = strings.TrimSpace(body.Machine)
	if body.Machine == "" {
		// Older workers introduced their machine by name before a separate id existed.
		body.Machine = body.Name
	}
	if body.Cores < 0 || body.Cores > api.MaxRunnerCores {
		h.fail(w, http.StatusUnprocessableEntity, fmt.Sprintf("cores is the machine's CPU cores, at most %d", api.MaxRunnerCores))
		return
	}
	if body.Model = strings.TrimSpace(body.Model); len(body.Model) > api.MaxRunnerModel || strings.ContainsAny(body.Model, "\r\n") {
		h.fail(w, http.StatusUnprocessableEntity, fmt.Sprintf("model is one line of at most %d bytes", api.MaxRunnerModel))
		return
	}
	if body.Slot < 0 || body.Slot > api.MaxRunnerSlots {
		h.fail(w, http.StatusUnprocessableEntity, fmt.Sprintf("slot is one of the runner's slots, 1 to %d", api.MaxRunnerSlots))
		return
	}
	worker := lease.Worker{Machine: body.Machine, ID: "worker_" + id, Handle: body.Handle, TakesUnassigned: body.TakesUnassigned, Slots: body.Slots, Slot: body.Slot, Server: server}
	// Live reaps expired leases as a side effect (an asleep one past
	// AsleepCeiling included), sending their jobs back to the queue before
	// this attach reads what is held.
	held, err := h.workers.desk.Live()
	if h.failed(w, err) {
		return
	}
	h.workers.mu.Lock()
	// A PROCESS ATTACHING NOW IS RUNNING, SO ITS COMPUTER IS AWAKE. A saved
	// asleep outlives the process that said it, and only a wake that same
	// process sends would clear it: copied onto this row, it would refuse every
	// job after a restart with nothing running.
	asleep := h.workers.machineAsleepLocked(worker)
	h.workers.wakeMachineLocked(worker)
	// The saved number wins, read through the ceiling, under whichever name
	// of this computer it was saved: a later name asking for more would
	// otherwise run past it, since a pull counts the leases of every name.
	if saved := h.workers.machineSlotsLocked(h.mode(), worker); saved > 0 {
		body.Slots, worker.Slots = saved, saved
	}
	// The server runner is the organization's from the start.
	newRunner, org := true, server
	for _, row := range h.workers.credentials {
		if row.Worker.Handle == worker.Handle && row.Worker.Machine == worker.Machine {
			newRunner, org = false, row.Org || server
			if body.Checkouts == nil {
				body.Checkouts = row.Checkouts
			}
			break
		}
	}
	h.workers.credentials[sha256.Sum256([]byte(credential))] = registeredWorker{
		Name: body.Name, OS: strings.TrimSpace(body.OS), Cores: attachedCores(body.Cores), Model: body.Model, Version: strings.TrimSpace(body.CodeafVersion),
		Last: h.workers.now(), Attached: h.workers.now(), Worker: worker, ParentSession: parent, Kind: body.Kind, Slots: body.Slots, LiveCapacity: body.LiveCapacity, Checkouts: body.Checkouts, Needs: strings.TrimSpace(body.Needs), Org: org,
	}
	h.workers.forgetQuietLocked(worker, held, h.runnerOfflineAfter())
	err = h.workers.saveRegistry()
	h.workers.mu.Unlock()
	if h.failed(w, err) {
		return
	}
	if asleep && h.failed(w, h.workers.desk.Sleep(worker.Machine, worker.Handle, false)) {
		return
	}
	if newRunner && h.config.Record != nil {
		_, err = h.config.Record.Append(r.Context(), record.Event{Kind: record.RunnerAdded, Handle: body.Handle, Object: "runner:" + body.Machine, Detail: body.Name})
		if h.failed(w, err) {
			return
		}
	}
	h.write(w, http.StatusCreated, api.WorkerAttached{Factory: h.factory, WorkerID: worker.ID, RunnerID: body.Machine, Credential: credential, Slots: body.Slots})
}

// machineAsleepLocked is whether the factory has worker's computer asleep. Every
// registration of a computer shares the word, and any of them saying it counts.
func (s *workerService) machineAsleepLocked(worker lease.Worker) bool {
	for _, row := range s.credentials {
		if row.Worker.Machine == worker.Machine && row.Worker.Handle == worker.Handle && row.Asleep {
			return true
		}
	}
	return false
}

func (s *workerService) wakeMachineLocked(worker lease.Worker) {
	for key, row := range s.credentials {
		if row.Worker.Machine == worker.Machine && row.Worker.Handle == worker.Handle {
			row.Asleep = false
			s.credentials[key] = row
		}
	}
}

// forgetQuietLocked removes the registrations of worker's own computer, for
// the same person, that have been silent past offline and hold no job. A
// computer attaches one registration per slot each time its factory moves to
// a new address (the app's own factory takes a new port on every start), and
// without this they collect forever. ONLY THAT PERSON'S OWN COMPUTER IS
// TOUCHED, and never a registration a lease names, so no running or sleeping
// job loses its worker. A worker whose quiet registration was removed and
// comes back is told it is not attached and attaches again.
func (s *workerService) forgetQuietLocked(worker lease.Worker, held []lease.Lease, offline time.Duration) {
	holding := map[string]bool{}
	for _, l := range held {
		holding[l.Worker] = true
	}
	now := s.now()
	for key, row := range s.credentials {
		if row.Worker.Handle != worker.Handle || row.Worker.Machine != worker.Machine || row.Worker.ID == worker.ID {
			continue
		}
		if holding[row.Worker.ID] || now.Sub(row.Last) <= offline {
			continue
		}
		delete(s.credentials, key)
	}
}

// sweepQuietRunners forgets the rows a restarted runner left behind. A
// RUNNER THAT RESTARTS ATTACHES EVERY SLOT AGAIN AT ONCE, while the rows of the
// process it replaced were heard moments before, so the attach keeps them
// ([workerService.forgetQuietLocked] forgets only quiet ones), and nothing
// else ever looked again: every restart added a machine's whole set of rows
// (15 became 30) and the old ones stayed, saying "Last 00:50", for good. An
// idle pull, which every live slot makes at least once a wait, forgets a row
// of its own computer and person once that row has been quiet past the runner
// timeout and holds no lease, exactly as the next attach would. It looks at
// most once per [heardSaveEvery], and reads the leases only when a row is
// quiet.
func (h *Handler) sweepQuietRunners(worker lease.Worker) {
	s := h.workers
	now := s.now()
	s.mu.Lock()
	if now.Sub(s.sweptAt) < heardSaveEvery && !now.Before(s.sweptAt) {
		s.mu.Unlock()
		return
	}
	s.sweptAt = now
	quiet := false
	for _, row := range s.credentials {
		if row.Worker.Handle == worker.Handle && row.Worker.Machine == worker.Machine && row.Worker.ID != worker.ID && now.Sub(row.Last) > lease.OfflineAfter {
			quiet = true
			break
		}
	}
	s.mu.Unlock()
	if !quiet {
		return
	}
	offline := h.runnerOfflineAfter()
	var held []lease.Lease
	if s.desk != nil {
		var err error
		if held, err = s.desk.Live(); err != nil {
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.credentials)
	s.forgetQuietLocked(worker, held, offline)
	if len(s.credentials) != before {
		if err := s.saveRegistry(); err != nil {
			s.err = err
		}
	}
}

// machineFor is the attached worker's machine for this handle, or "" when
// nobody with that handle has registered on this server.
func (h *Handler) machineFor(handle string) string {
	if h == nil || h.workers == nil || strings.TrimSpace(handle) == "" {
		return ""
	}
	h.workers.mu.RLock()
	defer h.workers.mu.RUnlock()
	for _, reg := range h.workers.credentials {
		if strings.EqualFold(reg.Worker.Handle, handle) && strings.TrimSpace(reg.Worker.Machine) != "" {
			return reg.Worker.Machine
		}
	}
	return ""
}

func (h *Handler) pullWorker(w http.ResponseWriter, r *http.Request) {
	if !h.workerReady(w) {
		return
	}
	ctx := r.Context()
	began := time.Now()
	if limit := requestWorker(r).PullDeadline; !limit.IsZero() {
		began = limit.Add(-h.workers.wait)
	}
	wait := time.NewTimer(h.workers.wait)
	defer wait.Stop()
	// AN OPEN PULL LOOKS AGAIN ONLY WHEN THE FLOOR CHANGED. Every runner slot
	// holds one open, and a look reads every job on the floor, so a timed
	// look made an idle machine read slots x jobs documents ten times a
	// second. Every input of a look (jobs, leases, the takes toggle, runner
	// settings) is a file under the root the watch follows, including writes
	// from another process. Joining before the first look keeps a change made
	// during it. A lease that only expires is requeued by the next pull, at
	// most one wait later. Without a filesystem watch the pull falls back to
	// a timed look.
	changed, leave := h.floorChanges()
	defer leave()
	blind, stop := h.blindLooks()
	defer stop()
	for {
		if ctx.Err() != nil {
			return
		}
		// The next request renews presence. Re-read a shortened policy on
		// notification, but never extend the original request's heartbeat.
		offlineAfter := h.runnerOfflineAfter()
		deadline := began.Add(min(h.workers.wait, offlineAfter/2))
		if !time.Now().Before(deadline) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// THE SAVED TOGGLE WINS. Attach records what this process was willing
		// to take. Once this handle has a persisted takes_unassigned map,
		// every pull the worker loop makes uses that map. Re-read each wait
		// so a toggle saved during the long poll is the next offer.
		worker, err := h.consent(requestWorker(r))
		if h.failed(w, err) {
			return
		}
		// Authorization already recorded this request's heartbeat. The
		// fixed pull deadline makes the next request renew it before expiry.
		h.sweepQuietRunners(worker)
		var access map[string]bool
		var accessErr error
		needSnapshot := lease.ServerRunner(worker)
		snapshotTaken := false
	recheck:
		if !time.Now().Before(deadline) || ctx.Err() != nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		worker.PullDeadline = deadline
		h.workers.mu.RLock()
		// Authorization captured the worker before this handler (and possibly
		// before a long-poll wait). A saved lowering governs every new lease,
		// including a request already waiting with the old capacity. Keep the
		// read lock through reservation so an owner write cannot pass between
		// reading the cap and handing another job out. No network work is held.
		current, known := h.workers.credentials[sha256.Sum256([]byte(bearer(r)))]
		if !known || current.Worker.ID != worker.ID {
			h.workers.mu.RUnlock()
			h.fail(w, http.StatusUnauthorized, "a bearer worker credential is required")
			return
		}
		if err := h.withWorkerSession(current, nil); err != nil {
			h.workers.mu.RUnlock()
			h.workerSessionRefused(w, err)
			return
		}
		if worker.Team && !lease.ServerRunner(worker) {
			if h.config.OrganizationRunnersOnly {
				h.workers.mu.RUnlock()
				h.fail(w, http.StatusForbidden, "this organization only allows organization runners")
				return
			}
			// A full organization machine is still online. Only fresh,
			// unpinned jobs wait for it. Snapshot GitHub availability outside
			// both worker and session locks, then recheck before reserving.
			if h.organizationOnlineLocked(offlineAfter) {
				needSnapshot = !snapshotTaken
				worker.PreferOrganization = accessErr != nil || access[worker.Handle]
			}
		}
		worker.Slots = h.workers.machineSlotsLocked(h.mode(), worker)
		worker.Owners = h.workers.machinePoolLocked(h.mode(), worker)
		worker.QuotedRetry = r.Header.Get(api.QuotedRetryHeader) == "1"
		// A worker that cannot run a step yet is answered as an asleep one is:
		// nothing to do, so the job stays queued for a runner that can.
		if h.workers.machineAsleepLocked(worker) || current.Needs != "" {
			h.workers.mu.RUnlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		floor, idle := h.idleFloor()
		worker.ReviewedMerge = r.Header.Get(api.WorkerMergeReviewHeader) == "1"
		worker.ModelQuote = r.Header.Get(api.WorkerModelQuoteHeader) == "1"
		look := idleLook{floor: floor, preferOrganization: worker.PreferOrganization, slots: worker.Slots, takes: fmt.Sprint(worker.TakesUnassigned), modelQuote: worker.ModelQuote, quotedRetry: worker.QuotedRetry, reviewedMerge: worker.ReviewedMerge}
		if (!needSnapshot || lease.ServerRunner(worker)) && idle && h.workers.lookedIdle(worker.ID, look) {
			h.workers.mu.RUnlock()
			wait.Reset(time.Until(deadline))
			select {
			case <-ctx.Done():
				if r.Context().Err() == nil {
					w.WriteHeader(http.StatusNoContent)
				}
				return
			case <-wait.C:
				w.WriteHeader(http.StatusNoContent)
				return
			case <-changed:
			case <-blind:
			}
			continue
		}
		if needSnapshot {
			// Snapshot outside the worker lock so other slots can report or
			// pull. Capacity and credentials must be checked again afterwards.
			h.workers.mu.RUnlock()
			access, accessErr = h.workers.githubAccess()
			needSnapshot, snapshotTaken = false, true
			goto recheck
		}
		orgCapErr := h.checkOrgMonthlyCap(0)
		githubAsks := map[int]githubAccessAsk{}
		accessBlocked, tierBlocked := false, false
		pullLooks.Add(1)
		spendBlocked := false
		var held lease.Lease
		err = h.withWorkerSession(current, func() error {
			return h.workers.st.WithSpendingPolicy(func(current factory.Spending, policyErr error) error {
				// Pull asks only for a billable candidate, with the same lease
				// lock held that settles runner reports. Read the ledger here
				// so a charge recorded after the poll began still counts.
				periodGate := sync.OnceValues(func() (func(string) error, error) {
					return h.factoryPeriodGate(current)
				})
				var err error
				if !time.Now().Before(deadline) || ctx.Err() != nil {
					return lease.ErrNoJob
				}
				held, err = h.workers.desk.PullWithSpendAdmission(worker, orgCapErr == nil, func(it factory.Item) bool {
					if run.TierBlocksExecution(it) {
						tierBlocked = true
						return false
					}
					allowed := false
					if policyErr == nil {
						gate, err := periodGate()
						allowed = err == nil && gate(factory.RepoOf(it)) == nil && h.checkJobProjectMonthlyCap(it.ID) == nil
					}
					spendBlocked = spendBlocked || !allowed
					// The server runner's own rule comes after the spend gates,
					// so a job held at a cap is never asked about GitHub.
					if !allowed || !lease.ServerRunner(worker) {
						return allowed
					}
					person := factory.NormalizeHandle(it.Person())
					available := access[person]
					if !available {
						accessBlocked = true
						if accessErr == nil && it.State == factory.StateQueued {
							githubAsks[it.ID] = githubAccessAsk{person: person, machine: it.WorktreeMachine}
						}
					}
					return available
				})
				return err
			})
		})
		h.workers.mu.RUnlock()
		// Check personal sessions only after releasing the lease lock.
		// A concurrent pull may hold the session lock while reserving work.
		h.askGitHubAccess(githubAsks)
		if tierBlocked && !h.floorUnchanged() {
			h.scheduleTierSettlement()
		}
		if h.workerSessionRefused(w, err) {
			return
		}
		// A spend denial can clear while the files stay unchanged, including
		// when UTC rolls into the next month.
		if time.Now().Before(deadline) && ctx.Err() == nil && idle && orgCapErr == nil && !spendBlocked && !accessBlocked && !tierBlocked && errors.Is(err, lease.ErrNoJob) {
			h.workers.keepIdle(worker.ID, look)
		}
		if err == nil {
			h.pulled(w, r, held)
			return
		}
		if errors.Is(err, lease.ErrWorkerBusy) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !errors.Is(err, lease.ErrNoJob) {
			h.workerError(w, err)
			return
		}
		if orgCapErr != nil {
			if errors.Is(orgCapErr, errOrgMonthlyCap) {
				w.WriteHeader(http.StatusNoContent)
			} else {
				status, words := orgMonthlyCapRefused(orgCapErr)
				h.fail(w, status, words)
			}
			return
		}
		wait.Reset(time.Until(deadline))
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
			w.WriteHeader(http.StatusNoContent)
			return
		case <-changed:
		case <-blind:
		}
	}
}

// pullLooks counts the looks pulls made: each one lists and decodes every job.
var pullLooks atomic.Int64

// idleLook is what a look that found nothing read: the floor's files, the
// worker's slots, consent to unassigned work and quote enforcement capabilities.
type idleLook struct {
	preferOrganization                     bool
	floor, takes                           string
	slots                                  int
	modelQuote, quotedRetry, reviewedMerge bool
}

// idleFloor is the floor a look reads, as one directory read and one stat of
// each file, and whether it can be trusted to say a look would find the same:
// true only while no lease is held. A HOLD CAN EXPIRE BY THE CLOCK ALONE, and a
// look is what requeues it, so with any hold on the floor every pull looks.
// AN IDLE MACHINE MUST NOT DECODE THE FLOOR TO LEARN NOTHING CHANGED: every
// runner slot holds a pull open and makes a fresh one each wait, and each look
// decoded every job on the floor, so fifteen idle slots on a floor of eighty
// jobs spent a third of the idle engine's CPU finding no work. The pull's own
// bookkeeping (the runner registry, the live record, the sources' poll record)
// is no input of a look, so it is not part of the floor.
func (h *Handler) idleFloor() (string, bool) {
	if h.workers.desk == nil || h.workers.st == nil {
		return "", false
	}
	unheld, err := h.workers.desk.Unheld()
	if err != nil || !unheld {
		return "", false
	}
	snap := snapshot(h.workers.st.Root())
	var b strings.Builder
	names := make([]string, 0, len(snap.files))
	for name := range snap.files {
		if snap.floorInput(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		b.WriteString(name)
		b.WriteByte(' ')
		b.WriteString(snap.files[name])
		b.WriteByte('\n')
	}
	return b.String(), true
}

func (s *workerService) lookedIdle(id string, look idleLook) bool {
	s.idleMu.Lock()
	defer s.idleMu.Unlock()
	last, ok := s.idle[id]
	return ok && last == look
}

func (s *workerService) keepIdle(id string, look idleLook) {
	s.idleMu.Lock()
	defer s.idleMu.Unlock()
	if s.idle == nil {
		s.idle = map[string]idleLook{}
	}
	s.idle[id] = look
}

// floorChanges is a channel that ticks when the factory root changes, and
// the call that stops it. With no watch it never ticks, and a pull waits out
// its wait.
func (h *Handler) floorChanges() (<-chan string, func()) {
	if h.watch == nil {
		return nil, func() {}
	}
	ch := h.watch.floor.join()
	return ch, func() { h.watch.floor.leave(ch) }
}

// blindLooks ticks only when the root has no filesystem watch, whose own
// fallback poll is slower than a pull's wait may be.
func (h *Handler) blindLooks() (<-chan time.Time, func()) {
	if h.watch != nil && h.watch.fs != nil {
		return nil, func() {}
	}
	tick := time.NewTicker(workerPollEvery)
	return tick.C, tick.Stop
}

func workerLease(held lease.Lease) api.WorkerLease {
	return api.WorkerLease{Runner: held.Machine, Owner: held.Handle, ThreadOnly: held.ThreadOnly, StopOnly: held.StopOnly, ID: held.ID, Job: held.Job, Worker: held.Worker, Machine: held.Machine, Handle: held.Handle, ExpiresAt: held.ExpiresAt}
}

func (h *Handler) pulled(w http.ResponseWriter, r *http.Request, held lease.Lease) {
	it, err := h.workers.st.GetSaved(held.Job)
	if h.failed(w, err) {
		return
	}
	var signals []lease.Signal
	if held.StopOnly {
		// Even an older worker must only carry the external cancellation.
		it.Thread, it.Talk = nil, ""
	} else {
		signals, err = h.workers.desk.Drain(held.ID, held.Worker)
		if h.workerError(w, err) {
			return
		}
	}
	job := h.withVersion(api.WorkerJob(it))
	job.Can = api.CanFor(it, requestWorker(r).Handle)
	// The lease holder's own copy keeps each step's chat, and carries each
	// step's whole report: they are how a resumed chat stage finds its
	// conversation again, and how the steps after it hear what came before.
	h.presentWorkerJob(r, &job)
	h.write(w, http.StatusOK, api.WorkerPull{
		Factory: h.factory, Lease: workerLease(held), Job: job, Signals: wireSignals(signals),
		ManageFindings: h.config.Mode == api.FactoryTeam && h.config.Stopped == nil,
	})
}

func wireSignals(in []lease.Signal) []api.WorkerSignal {
	out := make([]api.WorkerSignal, len(in))
	for i, s := range in {
		out[i] = api.WorkerSignal{Delivery: s.Delivery, PublishAnyway: s.PublishAnyway, Automatic: s.Automatic, Budget: s.Budget, ID: s.ID, Verb: s.Verb, Yes: s.Yes, Words: s.Words, Execution: s.Execution, Decision: s.Decision, By: s.By, Step: s.Step, Round: s.Round}
	}
	return out
}

func (h *Handler) heartbeatWorker(w http.ResponseWriter, r *http.Request) {
	if !h.workerReady(w) {
		return
	}
	held, err := h.workers.desk.Renew(r.PathValue("lease"), requestWorker(r).ID)
	if h.workerError(w, err) {
		return
	}
	// THE HEARTBEAT IS THE SIGNAL CHANNEL: what a person asked of the job
	// since the last beat rides back on the answer (lease/signals.go).
	var acknowledged [][]string
	if raw := r.Header.Get(api.SignalAcksHeader); raw != "" {
		var ids []string
		if err := json.Unmarshal([]byte(raw), &ids); err != nil {
			h.fail(w, http.StatusBadRequest, "invalid signal acknowledgements")
			return
		}
		acknowledged = [][]string{ids}
	}
	signals, err := h.workers.desk.DrainLive(held.ID, held.Worker, acknowledged...)
	if h.workerError(w, err) {
		return
	}
	h.write(w, http.StatusOK, api.WorkerHeartbeat{Factory: h.factory, Lease: workerLease(held), Signals: wireSignals(signals)})
}

// handBackWorker takes back a hold whose runner is quitting cleanly
// ([lease.Desk.HandBack]), so the job is on the queue at once instead of
// after the hold's silence runs out.
func (h *Handler) handBackWorker(w http.ResponseWriter, r *http.Request) {
	if !h.workerReady(w) {
		return
	}
	if h.workerError(w, h.workers.desk.HandBack(r.PathValue("lease"), requestWorker(r).ID)) {
		return
	}
	h.write(w, http.StatusOK, struct {
		Factory api.Factory `json:"factory"`
	}{h.factory})
}

func (h *Handler) reportWorker(w http.ResponseWriter, r *http.Request) {
	if !h.workerReady(w) {
		return
	}
	var raw bytes.Buffer
	defer r.Body.Close()
	r.Body = io.NopCloser(io.TeeReader(r.Body, &raw))
	var body api.WorkerReport
	if !h.decode(w, r, &body, false) {
		return
	}
	if err := workerReportHeaders(&body, r.Header); err != nil {
		h.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	report := api.ToWorkerReport(body)
	if err := checkStepConversations(report.Conversations); err != nil {
		h.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	held, err := h.workers.desk.ReportLease(r.PathValue("lease"), requestWorker(r).ID)
	if h.workerError(w, err) {
		return
	}
	h.keepHeldClaimFiles(held.Job, &report)
	if held.StopOnly {
		h.fail(w, http.StatusBadRequest, "a stop-only lease accepts only a stop acknowledgment")
		return
	}
	if held.ThreadOnly {
		rest := report
		rest.Thread, rest.Delivered, rest.ModelQuote = nil, nil, nil
		if !reflect.DeepEqual(rest, factory.RunReport{}) {
			h.fail(w, http.StatusBadRequest, "manager reply cannot change job steps")
			return
		}
		h.applyWorker(w, r, false, false, func(it *factory.Item) error {
			if err := run.ApplyThreadModelQuote(it, report.ModelQuote); err != nil {
				return err
			}
			return factory.MergeThread(it, report.Thread, report.Delivered)
		})
		return
	}
	headers := http.Header{}
	for _, name := range []string{"Idempotency-Key", api.StepModelsHeader, api.StepChatsHeader, api.StepRuntimeHeader} {
		if value := r.Header.Get(name); value != "" {
			headers.Set(name, value)
		}
	}
	_, digest, _ := retainedWorkerReport(api.WorkerRecovery{OriginalLease: r.PathValue("lease"), Body: raw.Bytes(), Headers: headers})
	capWait := report.Question != nil && report.QuestionKind == "cap"
	for _, step := range report.Stages {
		if step.State == factory.PhaseRunning {
			capWait = false
		}
	}
	var refused error
	var conversations []factory.StepConversation
	var job int
	committed := h.commitWorker(w, r, false, capWait, func(it *factory.Item) error {
		conversations, job = nil, it.ID
		before := failureKey(it.Failure)
		merge := it.Merging
		spentBefore := factory.JobSpent(*it)
		if advancesWorkerRound(*it, report) {
			if err := h.config.Store.CheckJobTeamExecution(*it, ""); err != nil {
				if !errors.Is(err, store.ErrOrgTeamResourceDenied) {
					return err
				}
				refused = err
			}
		}
		if refused != nil {
			if err := run.ApplyReportAccounting(it, report); err != nil {
				return err
			}
		} else if err := run.ApplyReport(it, report, h.workers.now()); err != nil {
			return err
		}
		if outcome := report.Merge; refused == nil && merge != nil && outcome != nil && h.config.Record != nil {
			event := record.Event{Job: it.ID, Handle: merge.By, Commit: merge.Commit, Detail: merge.Target()}
			switch outcome.State {
			case factory.MergeMerged:
				event.Kind = record.PRMerged
				// PRMerged's handle denotes GitHub's attribution. The person
				// who confirmed the merge may have used a different account.
				event.Handle = ""
				if outcome.PR != nil {
					event.Handle = outcome.PR.MergedBy
				}
				event.Detail = "Confirmed by @" + merge.By + " · " + merge.Target()
				if outcome.SHA != "" {
					event.Detail += " merged as " + outcome.SHA
				}
			case factory.MergeFailed:
				event.Kind = record.MergeRefused
				event.Detail += " · " + outcome.Why
			}
			if event.Kind != "" {
				if _, err := h.config.Record.Append(r.Context(), event); err != nil {
					return err
				}
			}
		}
		if refused == nil {
			// A refused round's results are not kept, nor is its talk.
			conversations = ranStepRounds(*it, report.Conversations)
		}
		// Whether the step heard a person's message is a fact either way.
		if err := factory.SettleStepMessages(it, report.StepMessages); err != nil {
			return err
		}
		if digest != "" {
			// Advance earlier acknowledgments with ordinary deltas too. Recovery
			// can then name cumulative spend despite an ambiguous later response.
			for i := range it.ReportReceipts {
				if it.ReportReceipts[i].Lease == r.PathValue("lease") {
					it.ReportReceipts[i].AdditionalCost += factory.JobSpent(*it) - spentBefore
				}
			}
			// Only the initial empty report creates a settlement anchor. Later
			// reports advance it without displacing it from bounded history.
			if reflect.DeepEqual(report, factory.RunReport{}) {
				it.ReportReceipts = append(it.ReportReceipts, factory.WorkerReportReceipt{Digest: digest, Lease: r.PathValue("lease"), Machine: requestWorker(r).Machine, Handle: factory.NormalizeHandle(requestWorker(r).Handle), At: h.workers.now()})
				if len(it.ReportReceipts) > factory.WorkerReportReceiptsMost {
					it.ReportReceipts = append([]factory.WorkerReportReceipt(nil), it.ReportReceipts[len(it.ReportReceipts)-factory.WorkerReportReceiptsMost:]...)
				}
			}
		}
		after := it.Failure
		// A PERSON'S STOP IS NOT A STEP THAT ERRORED: a worker whose run
		// stopped on a person's no reports the cut step with the stop on it,
		// and the person's answer is already on the record.
		if after == nil || after.Code == factory.CodeStopped || failureKey(after) == before || h.config.Record == nil {
			return nil
		}
		_, _ = h.config.Record.Append(r.Context(), record.Event{
			Kind: record.StepFailed, Job: it.ID,
			Detail: after.Code + " · " + after.Step + " · " + after.Next,
		})
		return nil
	})
	if committed {
		h.keepStepConversations(job, conversations)
	}
	if committed && !h.teamResourceRefused(w, refused) {
		h.finish(w, nil)
	}
}

func advancesWorkerRound(it factory.Item, report factory.RunReport) bool {
	for _, step := range report.Stages {
		if step.Round > 0 || step.State == factory.PhaseRunning {
			if advancesWorkerStep(it.Stream, step) {
				return true
			}
		}
	}
	return isRoundAdmission(report)
}

func advancesWorkerStep(stream *factory.Stream, step factory.StageReport) bool {
	if stream != nil {
		for _, phase := range stream.Phases {
			if phase.Name == step.Name {
				return step.Round > phase.Round || step.State == factory.PhaseRunning && phase.State != factory.PhaseRunning
			}
		}
	}
	return true
}

// A worker admits a fresh round with a proofless running-stage report before
// its executor starts. Settlement can include running stages too, but carries
// the results, costs, or other deltas separately.
func isRoundAdmission(report factory.RunReport) bool {
	if len(report.Stages) != 1 {
		return false
	}
	step := report.Stages[0]
	return step.State == factory.PhaseRunning && step.Result == nil && step.RoundCosts == nil &&
		reflect.DeepEqual(report, factory.RunReport{Stages: report.Stages})
}

func failureKey(f *factory.Failure) string {
	if f == nil {
		return ""
	}
	return f.Step + "\n" + f.Code + "\n" + f.Next + "\n" + f.At.UTC().Format(time.RFC3339Nano)
}

func (h *Handler) doneWorker(w http.ResponseWriter, r *http.Request) {
	if !h.workerReady(w) {
		return
	}
	var body api.WorkerDone
	if !h.decode(w, r, &body, true) {
		return
	}
	held, err := h.workers.desk.ReportLease(r.PathValue("lease"), requestWorker(r).ID)
	if h.workerError(w, err) {
		return
	}
	if held.StopOnly && body != (api.WorkerDone{}) {
		h.fail(w, http.StatusBadRequest, "a stop acknowledgment must be empty")
		return
	}
	if held.ThreadOnly {
		h.applyWorker(w, r, true, false, func(*factory.Item) error { return nil })
		return
	}
	state, ok := api.ToWorkerState(body)
	if !ok {
		h.fail(w, http.StatusUnprocessableEntity, "unknown final job state")
		return
	}
	merged, err := h.workers.desk.CarriedMerge(r.PathValue("lease"), requestWorker(r).ID)
	if h.workerError(w, err) {
		return
	}
	if merged {
		// A MERGE'S DONE IS NOT A PUBLISH. The job's pull request is already
		// out; its report said what the merge did, and the job stays done or
		// waits on the person whose merge failed.
		h.applyWorker(w, r, true, false, func(it *factory.Item) error {
			it.State = factory.StateShipped
			if m := it.Merging; m != nil && (m.State == factory.MergeQueued || m.State == factory.MergeMerging) {
				cp := *m
				cp.State, cp.Why = factory.MergeFailed, "the runner finished without saying what the merge did"
				it.Merging = &cp
				if h.config.Record != nil {
					_, _ = h.config.Record.Append(r.Context(), record.Event{Kind: record.MergeRefused, Job: it.ID, Handle: m.By, Commit: m.Commit, Detail: m.Target() + " · " + cp.Why})
				}
			}
			return nil
		})
		return
	}
	h.applyWorker(w, r, true, false, func(it *factory.Item) error {
		now := h.workers.now()
		if state == factory.StateNew && strings.TrimSpace(body.Reason) != "" {
			words := oneLine(body.Reason)
			if it.Stream == nil {
				it.Stream = &factory.Stream{}
			}
			if n := len(it.Stream.Log); n == 0 || it.Stream.Log[n-1].Text != words {
				it.Stream.Log = append(it.Stream.Log, factory.LogLine{At: now, Tone: "fail", Text: words})
			}
		}
		if state != factory.StateShipped {
			if it.PublishStatus != nil && it.PublishStatus.State == "failed" {
				it.State = factory.StateLanded
				return nil
			}
			return run.FinishReport(it, state, now)
		}
		if it.PullRequest != nil && (it.PullRequest.State == factory.PRMerged || it.PullRequest.State == factory.PRClosed) {
			it.State = factory.StateShipped
			factory.QueueCIFollowUp(it, now)
			return nil
		}
		if run.ExternalPRHeadChecked(*it) {
			return run.FinishReport(it, state, now)
		}
		// A JOB WHOSE WORK RAN ON ANOTHER MACHINE ENDS AS ITS RUN DID
		// (factory.RunsElsewhere), whatever the record holds. A route that
		// asks first writes the person's yes to Start as an approval, and
		// read as consent to publish here it would ship the job down the
		// native path below, which gives it the factory's Follow PR step:
		// the job then no longer reads as one whose pull request a run
		// delivered, the follow never records the head the run left, and
		// Merge says "no approved commit is recorded" for good (WorkAF r10).
		if factory.RunsElsewhere(*it) {
			return run.FinishReport(it, state, now)
		}
		// A WORKER NEVER APPROVES: done as shipped is a publish only beside
		// the job's recorded approval and a reported PR or comment; anything
		// else is the proof gate's to decide, as it always has been.
		trailer := ""
		if h.config.Record != nil {
			trailer, _ = h.config.Record.TrailerFor(r.Context(), it.ID, it.HeadCommit)
		}
		// A FOLLOW PR ROUND THAT CHANGED NOTHING PUBLISHES NOTHING, so it ends
		// watching its pull request with no approval to cite. It used to be
		// refused here ("job requires proof approval") whenever the round had
		// taken someone else's commits in first: the job's head was then a
		// commit nobody had approved, the runner dropped the refusal, and the
		// hold it never gave back ran out as "Runner went offline mid-step"
		// (found by the scenario tests, 2026-11-17).
		if trailer == "" && followRoundOver(*it) {
			it.State = factory.StateShipped
			factory.WatchPublishedPR(it)
			it.Stream.Ended = now
			it.Stream.Paused = false
			return nil
		}
		if trailer == "" || (it.PullRequest == nil && it.CommentURL == "") {
			return run.FinishReport(it, state, now)
		}
		if err := run.ShipPublished(it, now); err != nil {
			return err
		}
		// The approved proof is already out, so a record that cannot take the
		// line does not strand the job's lease.
		detail := "comment · " + it.CommentURL
		if it.PullRequest != nil {
			detail = "pr · " + it.PullRequest.URL
		}
		handle := requestWorker(r).Handle
		if it.Approval != nil && it.Approval.Automatic {
			handle = ""
		}
		_, _ = h.config.Record.Append(r.Context(), record.Event{Kind: record.Posted, Job: it.ID, Handle: handle, Cost: jobCost(*it), Detail: detail})
		return nil
	})
}

// followRoundOver says the job's Follow PR round has already reported itself
// over with nothing to publish: its open pull request is being watched again,
// and nothing is asked or under way.
func followRoundOver(it factory.Item) bool {
	f, pr := it.FollowUp, it.PullRequest
	return f != nil && pr != nil && pr.State == factory.PROpen && (f.State == "watching" || f.State == "healthy") &&
		it.Publish == "pr" && it.Stream != nil && it.Question == "" && it.Asking == nil && !it.Publishing && !it.Manual
}

// approval is the job's recorded approval as its trailer, "" for none.
func (h *Handler) approval(ctx context.Context, id int) string {
	if h.config.Record == nil {
		return ""
	}
	trailer, err := h.config.Record.Trailer(ctx, id)
	if err != nil || !run.ValidTrailer(trailer) {
		return ""
	}
	return trailer
}

func (h *Handler) applyWorker(w http.ResponseWriter, r *http.Request, complete, capWait bool, apply func(*factory.Item) error) {
	if h.commitWorker(w, r, complete, capWait, apply) {
		h.finish(w, nil)
	}
}

func (h *Handler) commitWorker(w http.ResponseWriter, r *http.Request, complete, capWait bool, apply func(*factory.Item) error) bool {
	// Validation failures are distinct from storage failures, so a caller can
	// correct its report without mistaking disk failure for bad input.
	var invalid error
	err := h.workers.desk.Apply(r.PathValue("lease"), requestWorker(r).ID, complete, capWait, func(it *factory.Item) error {
		invalid = apply(it)
		return invalid
	})
	if errors.Is(invalid, store.ErrOrgTeamResourceDenied) {
		h.teamResourceRefused(w, invalid)
		return false
	}
	if invalid != nil {
		h.fail(w, http.StatusUnprocessableEntity, invalid.Error())
		return false
	}
	return !h.workerError(w, err)
}

func (h *Handler) workerError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, lease.ErrWorker):
		h.fail(w, http.StatusForbidden, "lease belongs to another worker")
		return true
	case errors.Is(err, lease.ErrWithdrawn):
		w.Header().Set(api.LeaseWithdrawnHeader, "1")
		h.fail(w, http.StatusConflict, "lease was withdrawn")
		return true
	case errors.Is(err, lease.ErrStopped):
		w.Header().Set(api.LeaseStoppedHeader, "1")
		h.fail(w, http.StatusConflict, "lease is no longer live")
		return true
	case errors.Is(err, lease.ErrNoLease):
		h.fail(w, http.StatusConflict, "lease is no longer live")
		return true
	case errors.Is(err, store.ErrNotFound):
		h.fail(w, http.StatusNotFound, "job not found")
		return true
	default:
		return h.failed(w, err)
	}
}

func (h *Handler) workerPublishCheck(w http.ResponseWriter, r *http.Request) {
	if !h.workerReady(w) {
		return
	}
	if h.workerError(w, h.workers.desk.CheckPublish(r.PathValue("lease"), requestWorker(r).ID)) {
		return
	}
	h.write(w, http.StatusOK, struct{}{})
}

// attachedCoresMost bounds a reported core count; a larger or negative one is
// not a machine's and reads as unsaid.
const attachedCoresMost = 4096

func attachedCores(n int) int {
	if n <= 0 || n > attachedCoresMost {
		return 0
	}
	return n
}
