package serve

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

func (h *Handler) v2Routes() {
	h.route("/v1/settings", map[string]http.HandlerFunc{http.MethodGet: h.runnerPolicy, http.MethodPatch: h.runnerPolicy})
	h.route("/v1/rules", map[string]http.HandlerFunc{http.MethodGet: h.houseRules, http.MethodPut: h.houseRules})
	h.markPassiveReadAskingGitHub(http.MethodGet, routesPath)
	h.route(routesPath, map[string]http.HandlerFunc{http.MethodGet: h.routes, http.MethodPut: h.routes})
	h.route("/v1/pipeline-library", map[string]http.HandlerFunc{http.MethodGet: h.pipelineLibrary, http.MethodPut: h.pipelineLibrary})
	h.route("/v1/routes/test", map[string]http.HandlerFunc{http.MethodPost: h.routesTest})
	h.route("/v1/spending", map[string]http.HandlerFunc{http.MethodGet: h.spending, http.MethodPatch: h.spending})
	h.read("/v1/runners", h.runnersDirectory)
	h.route("/v1/runners/attach", map[string]http.HandlerFunc{http.MethodPost: h.attachWorker})
	h.read("/v1/runners/pull", h.pullWorker)
	h.route("/v1/runners/presence", map[string]http.HandlerFunc{http.MethodPost: h.runnerPresence})
	h.read("/v1/runner/self", h.runnerSelf)
	h.route("/v1/runners/{runner}", map[string]http.HandlerFunc{http.MethodPut: h.runnerSettings})
	h.route("/v1/org/runners/{runner}", map[string]http.HandlerFunc{http.MethodPut: h.runnerOrg})
	h.route("/v1/runners/leases/{lease}/heartbeat", map[string]http.HandlerFunc{http.MethodPost: h.heartbeatWorker})
	h.route("/v1/runners/leases/{lease}/report", map[string]http.HandlerFunc{http.MethodPost: h.reportWorker})
	h.route("/v1/runners/leases/{lease}/claim-files/{file}", map[string]http.HandlerFunc{http.MethodPut: h.putWorkerClaimFile})
	h.route("/v1/runners/leases/{lease}/done", map[string]http.HandlerFunc{http.MethodPost: h.doneWorker})
	h.route("/v1/runners/leases/{lease}/handback", map[string]http.HandlerFunc{http.MethodPost: h.handBackWorker})
	h.route("/v1/runners/recover/{id}", map[string]http.HandlerFunc{http.MethodPost: h.recoverWorkerReport, http.MethodGet: h.workerRecoveryStatus})
	h.read("/v1/people", h.peopleDirectory)
	h.route("/v1/people/{handle}/role", map[string]http.HandlerFunc{http.MethodPut: h.personRole})
	h.route("/v1/me/time-zone", map[string]http.HandlerFunc{http.MethodGet: h.personTimeZone, http.MethodPut: h.personTimeZone})
	h.route("/v1/people/{handle}/sessions", map[string]http.HandlerFunc{http.MethodGet: h.personSessions, http.MethodDelete: h.operatorRevokePerson})
	h.route("/v1/people/{handle}/sessions/{id}", map[string]http.HandlerFunc{http.MethodDelete: h.revokePersonSession})
	h.route("/v1/people/{handle}/identity-links", map[string]http.HandlerFunc{http.MethodGet: h.identityLinks, http.MethodPost: h.identityLinks})
	h.route("/v1/people/{handle}/identity-links/{id}", map[string]http.HandlerFunc{http.MethodDelete: h.revokeIdentityLink})
	h.route("/v1/people/{handle}/identity-links/{id}/confirm", map[string]http.HandlerFunc{http.MethodPost: h.confirmIdentityLink})
	h.read("/v1/collaboration", h.peopleCollaboration)
	h.route("/v1/access/links", map[string]http.HandlerFunc{http.MethodGet: h.accessLinks, http.MethodPost: h.createAccessLink})
	h.route("/v1/access/links/{id}", map[string]http.HandlerFunc{http.MethodDelete: h.revokeAccessLink})
	h.read("/v1/activity", h.audit)
	h.read("/v1/sources/{name}/log", h.sourceLog)
	h.route("/v1/repos/{owner}/{repo}", map[string]http.HandlerFunc{http.MethodPut: h.repoPower, http.MethodDelete: h.repoRemove})
}

// runnerList is the CALLER's own machines and nobody else's. A teammate's
// machine, checkout, slot count or heartbeat is never serialized to anyone,
// the operator included (FS0/FS15 privacy), so the owner filter runs before a
// row is built rather than being trimmed from the result. Repository
// visibility still bounds the job ids and checkouts of the caller's own rows.
func (h *Handler) runnerList(r *http.Request, owner string) ([]api.Runner, error) {
	owners := h.machineOwners(r, h.machineViewer(r))
	// THE ORGANIZATION'S SERVER RUNNER is listed to its operator and admins,
	// who answer for the organization's machines; to nobody else.
	if _, admin := h.roleAdministrator(r); len(owners) > 0 && (admin || h.isOperator(r)) && h.mode() == api.FactoryTeam {
		owners = append(owners, factory.ServerRunnerHandle)
	}
	if len(owners) == 0 || (owner != "" && !slices.Contains(owners, factory.NormalizeHandle(owner))) {
		return []api.Runner{}, nil
	}
	held, err := h.leases()
	if err != nil {
		return nil, err
	}
	h.workers.mu.RLock()
	rows := []registeredWorker{}
	live := map[string]bool{}
	// ONE ATTESTATION: a runner follows capacity by the newest attachment
	// across every name the viewer has for its machine, the same reading a
	// resize that needs live capacity makes (setRunner).
	for _, row := range h.workers.credentials {
		rows = append(rows, row)
		if _, done := live[row.Worker.Machine]; !done {
			_, live[row.Worker.Machine] = h.workers.newestAttestationLocked(owners, row.Worker.Machine)
		}
	}
	h.workers.mu.RUnlock()
	by := map[string]*api.Runner{}
	for _, row := range rows {
		if !slices.Contains(owners, factory.NormalizeHandle(row.Worker.Handle)) {
			continue
		}
		key := ownerShown(owners, row.Worker.Handle) + "\x00" + row.Worker.Machine
		got := by[key]
		if got == nil || row.Last.After(got.LastSeen) {
			got = &api.Runner{ID: row.Worker.Machine, Name: row.Name, Owner: ownerShown(owners, row.Worker.Handle), Kind: row.Kind, Slots: row.Slots, LiveCapacity: live[row.Worker.Machine], State: api.RunnerIdle, Checkouts: []api.Checkout{}, Jobs: []int{}, LastSeen: row.Last, OS: row.OS, Cores: row.Cores}
			if got.Kind == "" {
				got.Kind = api.RunnerCI
			}
			if row.Org {
				got.OrgOwned, got.OrgName = true, h.factory.Name
			}
			got.OS, got.Cores, got.Model = row.OS, row.Cores, row.Model
			if got.Slots <= 0 {
				got.Slots = api.DefaultRunnerSlots
			}
			if row.Asleep {
				got.State = api.RunnerAsleep
			} else if !h.clock().Before(row.Last.Add(h.runnerOfflineAfter())) {
				got.State = api.RunnerOffline
			} else if row.Needs != "" {
				// The same test the pull withholds leases on, so a runner that
				// takes no job never reads as idle.
				got.State, got.Reason = row.Needs, api.RunnerNeedReason(row.Needs)
			}
			for _, checkout := range row.Checkouts {
				if h.repoVisible(r, checkout.Repo) {
					got.Checkouts = append(got.Checkouts, checkout)
				}
			}
			by[key] = got
		}
	}
	for _, l := range held {
		got := by[ownerShown(owners, l.Handle)+"\x00"+l.Machine]
		if got == nil {
			continue
		}
		if h.config.Store != nil {
			it, err := h.config.Store.Get(l.Job)
			if err != nil {
				return nil, err
			}
			if !h.jobReadable(r, it) {
				continue
			}
		}
		got.Jobs = append(got.Jobs, l.Job)
		if l.Worker != "" {
			got.ActiveSlots = append(got.ActiveSlots, api.RunnerActiveSlot{ID: l.Worker, Job: l.Job})
		}
		if got.State == api.RunnerIdle {
			got.State = api.RunnerBusy
		}
	}
	out := []api.Runner{}
	for _, got := range by {
		sort.Ints(got.Jobs)
		sort.Slice(got.ActiveSlots, func(i, j int) bool {
			return got.ActiveSlots[i].Job < got.ActiveSlots[j].Job
		})
		out = append(out, *got)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Owner == out[j].Owner {
			return out[i].ID < out[j].ID
		}
		return out[i].Owner < out[j].Owner
	})
	return out, nil
}

func (h *Handler) runnersDirectory(w http.ResponseWriter, r *http.Request) {
	rows, err := h.runnerList(r, "")
	if h.failed(w, err) || h.authFailed(w, r) {
		return
	}
	owners := make([]string, 0, len(rows))
	for _, row := range rows {
		owners = append(owners, row.Owner)
	}
	h.write(w, http.StatusOK, api.Runners{Factory: h.factory, Runners: rows, People: h.signedInPeople(owners), SlotsPolicy: api.CurrentRunnerSlotsPolicy()})
}

func (h *Handler) runnerPresence(w http.ResponseWriter, r *http.Request) {
	var body api.RunnerPresence
	if !h.decode(w, r, &body, false) || !h.workerReady(w) {
		return
	}
	worker := requestWorker(r)
	if h.failed(w, h.workers.desk.Sleep(worker.Machine, worker.Handle, body.Asleep)) {
		return
	}
	h.workers.mu.Lock()
	for key, row := range h.workers.credentials {
		if row.Worker.Machine == worker.Machine && row.Worker.Handle == worker.Handle {
			row.Asleep = body.Asleep
			row.Last = h.workers.now()
			h.workers.credentials[key] = row
		}
	}
	err := h.workers.saveRegistry()
	h.workers.mu.Unlock()
	h.finish(w, err)
}

func (h *Handler) runnerSettings(w http.ResponseWriter, r *http.Request) {
	var body api.RunnerSettings
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Slots < 1 || body.Slots > api.MaxRunnerSlots {
		h.fail(w, http.StatusUnprocessableEntity, fmt.Sprintf("slots must be from 1 to %d", api.MaxRunnerSlots))
		return
	}
	handle, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	// Every refusal below, up to clearPhase, carries api.PhaseHeader (phase.go
	// marks the route): nothing has been changed. The marker is cleared
	// immediately before the first change, so a failure of the save or of the
	// event after it reads as uncertain to a client.
	// The runner is the caller's under any name that is theirs: a computer
	// registered before GitHub is the same runner the roster showed them.
	owners := h.machineOwners(r, handle)
	h.workers.mu.Lock()
	found, live := h.workers.newestAttestationLocked(owners, r.PathValue("runner"))
	if found && body.RequireLiveCapacity && !live {
		// Judged under the lock that writes: a worker that restarted onto an
		// older binary between the caller's read and now is seen here.
		h.workers.mu.Unlock()
		h.fail(w, http.StatusConflict, "that runner's worker cannot follow a capacity change; update it first")
		return
	}
	if found {
		clearPhase(w)
		// EVERY NAME OF THE COMPUTER TAKES THE NUMBER, the caller's and any
		// other it shares one cap with: that cap is the smallest any of them
		// saved ([workerService.machineSlotsLocked]), so a name left out would
		// hold a raise back.
		pool := h.workers.machinePoolLocked(h.mode(), lease.Worker{Machine: r.PathValue("runner")})
		for key, row := range h.workers.credentials {
			if row.Worker.Machine == r.PathValue("runner") && (slices.Contains(owners, factory.NormalizeHandle(row.Worker.Handle)) || slices.Contains(pool, row.Worker.Handle)) {
				row.Slots = body.Slots
				row.Worker.Slots = body.Slots
				// ABSENT CHECKOUTS ARE UNCHANGED: a capacity change must never
				// erase the repositories this runner has. Only a list that was
				// sent, even an empty one, replaces them.
				if body.Checkouts != nil {
					row.Checkouts = body.Checkouts
				}
				h.workers.credentials[key] = row
			}
		}
		err = h.workers.saveRegistry()
	}
	h.workers.mu.Unlock()
	if !found {
		h.fail(w, http.StatusNotFound, "runner not found")
		return
	}
	if h.failed(w, err) {
		return
	}
	if h.config.Record != nil {
		_, err = h.config.Record.Append(r.Context(), record.Event{Kind: record.RunnerChanged, Handle: handle, Object: "runner:" + r.PathValue("runner"), Detail: "capacity changed"})
	}
	h.finish(w, err)
}

// runnerSelf answers (its path is /v1/runner/self, singular, so no machine
// named "self" can ever collide with PUT /v1/runners/{runner}) a runner's own credential with the capacity its owner
// saved. The worker polls it to follow a raise or a lowering without a
// restart. Person tokens never reach it (workerPath), and the body names
// nothing but this machine's own number and how many jobs started now may
// run above it.
func (h *Handler) runnerSelf(w http.ResponseWriter, r *http.Request) {
	if !h.workerReady(w) {
		return
	}
	self := requestWorker(r)
	over := 0
	if h.workers != nil && h.workers.desk != nil {
		n, err := h.workers.desk.OverLimit(self)
		if h.failed(w, err) {
			return
		}
		over = n
	}
	asleep := false
	if h.workers != nil {
		h.workers.mu.RLock()
		asleep = h.workers.machineAsleepLocked(self)
		h.workers.mu.RUnlock()
	}
	h.write(w, http.StatusOK, api.RunnerSelf{Slots: self.Slots, OverLimit: over, Asleep: asleep})
}

// registryFile is the runner registry's document under the factory root.
const registryFile = "runners.json"

// saveRegistry persists only credential hashes and public runner facts under the service lock.
func (s *workerService) saveRegistry() error {
	s.publishCapacityLocked()
	if s.st == nil {
		return nil
	}
	rows := map[string]registeredWorker{}
	for key, row := range s.credentials {
		rows[hex.EncodeToString(key[:])] = row
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.st.Root(), ".runners-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(s.st.Root(), registryFile)); err != nil {
		return err
	}
	for key, row := range s.credentials {
		row.persistedLast = row.Last
		s.credentials[key] = row
	}
	s.savedAt = s.now()
	return nil
}

// readRegistry is the saved registry, empty when none was ever saved.
func readRegistry(root string) (map[string]registeredWorker, error) {
	rows := map[string]registeredWorker{}
	data, err := os.ReadFile(filepath.Join(root, registryFile))
	if errors.Is(err, os.ErrNotExist) {
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *workerService) loadRegistry() error {
	defer s.publishCapacityLocked()
	if s.st == nil {
		return nil
	}
	rows, err := readRegistry(s.st.Root())
	if err != nil {
		return err
	}
	for key, row := range rows {
		raw, err := hex.DecodeString(key)
		if err != nil || len(raw) != 32 {
			return errors.New("invalid runner credential hash")
		}
		var hash [32]byte
		copy(hash[:], raw)
		// A row saved before the ceiling existed may hold more than it. It is
		// granted the ceiling from here on, so the roster, /v1/runner/self and
		// the worker agree. Held leases are untouched: the desk only counts
		// them against the cap, so nothing running is cancelled.
		row.Slots = grantedRunnerSlots(row.Slots)
		row.Worker.Slots = row.Slots
		row.persistedLast = row.Last
		s.credentials[hash] = row
	}
	return nil
}

// newestAttestationLocked reads whether a machine is owned by any of handles and
// whether its NEWEST attach said it follows capacity changes while running.
// The newest is by Attached; rows that tie (all saved before the field existed,
// or issued in the same instant) must ALL attest, so an ambiguity can only
// withhold a write and never allow one. The caller holds workers.mu.
func (s *workerService) newestAttestationLocked(handles []string, machine string) (found, live bool) {
	var newest time.Time
	for _, row := range s.credentials {
		if row.Worker.Machine != machine || !slices.Contains(handles, factory.NormalizeHandle(row.Worker.Handle)) {
			continue
		}
		switch {
		case !found || row.Attached.After(newest):
			found, live, newest = true, row.LiveCapacity, row.Attached
		case row.Attached.Equal(newest):
			live = live && row.LiveCapacity
		}
	}
	return found, live
}

// machinePoolLocked is every handle whose leases on worker's computer count
// against its cap ([lease.Worker.Owners]). A solo factory is one person's,
// so every registration of that computer (before GitHub and after it, which a
// resize gives the same cap) is one pool; in an organization a registration
// is its person's own. The caller holds w.mu.
func (w *workerService) machinePoolLocked(mode string, worker lease.Worker) []string {
	if mode != api.FactorySolo || worker.Machine == "" {
		return nil
	}
	var out []string
	for _, row := range w.credentials {
		if row.Worker.Machine == worker.Machine && !slices.Contains(out, row.Worker.Handle) {
			out = append(out, row.Worker.Handle)
		}
	}
	return out
}

// machineSlotsLocked is the one cap of worker's computer, read through the
// ceiling. ONE COMPUTER HAS ONE LIMIT: attach, pull and a resize read or
// write it for every registration that shares the computer's leases (its own
// handle's and its pool's, [workerService.machinePoolLocked]), so no name the
// computer goes by runs past it. Names that disagree (saved by an older
// factory) hold the smallest until the owner sets a number. Zero when the
// computer has no registration yet. The caller holds w.mu.
func (w *workerService) machineSlotsLocked(mode string, worker lease.Worker) int {
	pool := w.machinePoolLocked(mode, worker)
	slots := 0
	for _, row := range w.credentials {
		if row.Worker.Machine != worker.Machine || (row.Worker.Handle != worker.Handle && !slices.Contains(pool, row.Worker.Handle)) {
			continue
		}
		if n := grantedRunnerSlots(row.Slots); slots == 0 || n < slots {
			slots = n
		}
	}
	return slots
}

// The saved runner setting is the one cap. Old rows with no setting use the
// same default the roster showed, and a legacy execution copy cannot override
// that setting or turn a missing value into unlimited leases.
func grantedRunnerSlots(saved int) int {
	if saved <= 0 {
		return api.DefaultRunnerSlots
	}
	return min(saved, api.MaxRunnerSlots)
}
