package serve

import (
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// machineRow is one machine after its slots are folded together. Handle
// stays off the wire: /v1/me already names the caller, and another person's
// handle is not a roster entry.
type machineRow struct {
	Handle string
	api.Machine
	// held is every job the machine's slots hold. Machine.Job names one of
	// them, the one heard from last; held lets an announcement keep the job
	// it named while the machine still holds it ([Handler.machineEvents]).
	held []int
	// offlineAt keeps the timer on the same timeout as this status.
	offlineAt time.Time
}

// leases is the live holds, or none when this handler has no claims desk.
// A read reaps expired holds the same way a pull does.
func (h *Handler) leases() ([]lease.Lease, error) {
	if h.workers == nil || h.workers.desk == nil {
		return nil, nil
	}
	return h.workers.desk.Live()
}

func (h *Handler) clock() time.Time {
	if h.config.Now != nil {
		return h.config.Now()
	}
	if h.workers != nil && h.workers.now != nil {
		return h.workers.now()
	}
	return time.Now()
}

// beat is when the hold began and when it was last renewed. A lease written
// before those fields existed uses expiry minus the TTL, which is where the
// renewal clock already lived.
func (h *Handler) beat(held lease.Lease) (at, since time.Time) {
	at = held.HeartbeatAt
	if at.IsZero() {
		ttl := lease.DefaultTTL
		if h.workers != nil && h.workers.desk != nil {
			ttl = h.workers.desk.TTL()
		}
		at = held.ExpiresAt.Add(-ttl)
	}
	since = held.Since
	if since.IsZero() {
		since = at
	}
	return at, since
}

// roster folds attached slots into one row per handle and machine. Status
// is offline when the last heartbeat is sixty seconds old or older; a
// live lease does not keep a quiet machine busy.
func (h *Handler) roster(now time.Time, leases []lease.Lease) []machineRow {
	if h.workers == nil {
		return nil
	}
	h.workers.mu.RLock()
	rows := make([]registeredWorker, 0, len(h.workers.credentials))
	for _, row := range h.workers.credentials {
		rows = append(rows, row)
	}
	h.workers.mu.RUnlock()

	type acc struct {
		handle, name, os, version string
		last                      time.Time
		job                       int
		jobAt                     time.Time
		held                      []int
		asleep                    bool
	}
	by := map[string]*acc{}
	var keys []string
	machineOf := func(row registeredWorker) string {
		name := strings.TrimSpace(row.Worker.Machine)
		if name == "" {
			name = row.Name
		}
		return name
	}
	for _, row := range rows {
		name := machineOf(row)
		key := row.Worker.Handle + "\x00" + name
		got := by[key]
		if got == nil {
			got = &acc{handle: row.Worker.Handle, name: name, os: row.OS, version: row.Version, last: row.Last, asleep: row.Asleep}
			by[key] = got
			keys = append(keys, key)
		}
		if row.Last.After(got.last) {
			got.last = row.Last
			got.asleep = row.Asleep
			if row.OS != "" {
				got.os = row.OS
			}
			if row.Version != "" {
				got.version = row.Version
			}
		}
	}
	heldByWorker := map[string]lease.Lease{}
	for _, held := range leases {
		heldByWorker[held.Worker] = held
	}
	for _, row := range rows {
		held, ok := heldByWorker[row.Worker.ID]
		if !ok {
			continue
		}
		got := by[row.Worker.Handle+"\x00"+machineOf(row)]
		got.held = append(got.held, held.Job)
		at, _ := h.beat(held)
		if got.job == 0 || at.After(got.jobAt) || (at.Equal(got.jobAt) && (got.job == 0 || held.Job < got.job)) {
			got.job = held.Job
			got.jobAt = at
		}
	}
	limit := h.runnerOfflineAfter()
	out := make([]machineRow, 0, len(keys))
	for _, key := range keys {
		got := by[key]
		status := api.MachineIdle
		if got.asleep {
			status = api.RunnerAsleep
		} else if got.last.IsZero() || !now.Before(got.last.Add(limit)) {
			status = api.MachineOffline
		} else if got.job != 0 {
			status = api.MachineBusy
		}
		out = append(out, machineRow{
			Handle:    got.handle,
			offlineAt: got.last.Add(limit),
			Machine: api.Machine{
				Name: got.name, OS: got.os, CodeafVersion: got.version,
				Status: status, Job: got.job, LastHeartbeat: got.last,
			},
			held: got.held,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Handle < out[j].Handle
	})
	return out
}

// viewerMachines is the caller's own roster. A different handle's machines
// are left out; those appear only as held_by on a job this caller can see.
func (h *Handler) viewerMachines(owners []string) ([]api.Machine, error) {
	leases, err := h.leases()
	if err != nil {
		return nil, err
	}
	out := []api.Machine{}
	at := map[string]int{}
	roster := h.roster(h.clock(), leases)
	for _, row := range roster {
		if !slices.Contains(owners, factory.NormalizeHandle(row.Handle)) {
			continue
		}
		// One computer registered under two of the caller's names is one
		// machine, as busy as either registration says.
		if i, seen := at[row.Machine.Name]; seen {
			if row.Machine.Status == api.MachineBusy && out[i].Status != api.MachineBusy {
				out[i] = row.Machine
			}
			continue
		}
		at[row.Machine.Name] = len(out)
		out = append(out, row.Machine)
	}
	return out, nil
}

// applyPresence stamps live holds onto jobs and counts every machine, not
// only the caller's. The counts are the floor's; the names of other people
// stay on the job they are already allowed to see.
func (h *Handler) applyPresence(jobs []api.Job) (online, busy int, err error) {
	leases, err := h.leases()
	if err != nil {
		return 0, 0, err
	}
	roster := h.roster(h.clock(), leases)
	capacity := h.executionCapacity(leases)
	for _, row := range roster {
		switch row.Status {
		case api.MachineBusy:
			busy++
			online++
		case api.MachineIdle:
			online++
		}
	}
	byJob := map[int]lease.Lease{}
	for _, held := range leases {
		byJob[held.Job] = held
	}
	names := map[string]string{}
	var registered []registeredWorker
	if h.workers != nil {
		h.workers.mu.RLock()
		for _, row := range h.workers.credentials {
			registered = append(registered, row)
			name := strings.TrimSpace(row.Worker.Machine)
			if name == "" {
				name = row.Name
			}
			names[row.Worker.ID] = name
		}
		h.workers.mu.RUnlock()
	}
	for i := range jobs {
		presentPinnedComputer(&jobs[i], roster, h.clock())
		h.presentComputersDown(&jobs[i], registered, h.clock())
		presentQueuedCapacity(&jobs[i], capacity)
		h.presentUnassignedWait(&jobs[i])
		if p := jobs[i].Publishing; p != nil && p.State == "queued" && jobs[i].Desk != nil && jobs[i].Desk.WorktreeMachine != "" {
			online := false
			for _, row := range roster {
				if row.Name == jobs[i].Desk.WorktreeMachine && row.Status != api.MachineOffline {
					online = true
				}
			}
			copy := *p
			copy.Code, copy.Detail = "", ""
			if !online {
				copy.Code, copy.Detail = "machine_offline", "Publishing waits for "+jobs[i].Desk.WorktreeMachine
			}
			jobs[i].Publishing = &copy
		}
		held, ok := byJob[jobs[i].ID]
		if !ok {
			continue
		}
		at, since := h.beat(held)
		machine := held.Machine
		if machine == "" {
			machine = names[held.Worker]
		}
		// AN AGENTFIELD JOB RUNS ON ITS NODE, not on the runner holding its
		// lease here: that runner only watches the run. Its runner words
		// (the node and its machine) stay.
		if strings.TrimSpace(jobs[i].RunOn) == "" {
			jobs[i].Runner, jobs[i].RunnerSlot = machine, held.Slot
		}
		jobs[i].HeldBy = &api.HeldBy{Machine: machine, Handle: held.Handle, HeartbeatAt: at, Since: since}
	}
	return online, busy, nil
}

// savedTakes is the caller's persisted toggle. No store and no saved map
// are both an empty object: the field has always been present.
func (h *Handler) savedTakes(handle string) (map[string]bool, error) {
	if h.config.Store == nil {
		return map[string]bool{}, nil
	}
	saved, set, err := h.config.Store.Takes(handle)
	if err != nil || !set || saved == nil {
		if err != nil {
			return nil, err
		}
		return map[string]bool{}, nil
	}
	return saved, nil
}

// consent applies a saved toggle over the consent the worker sent at attach.
// Until this handle has been saved, the attach map stands, so a loopback
// worker still takes every unassigned job.
func (h *Handler) consent(worker lease.Worker) (lease.Worker, error) {
	worker.Team = h.mode() == api.FactoryTeam
	worker.Solo = h.mode() == api.FactorySolo
	if worker.Team {
		worker.TakesUnassigned = nil
		return worker, nil
	}
	if h.config.Store == nil {
		return worker, nil
	}
	saved, set, err := h.config.Store.Takes(worker.Handle)
	if err != nil || !set {
		return worker, err
	}
	worker.TakesUnassigned = saved
	return worker, nil
}

func (h *Handler) setTakes(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	var body map[string]bool
	if !h.decode(w, r, &body, false) {
		return
	}
	// The saved map belongs to the same handle GET /v1/me names: the signed-in
	// caller when there is one, otherwise the factory's connected login.
	handle, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	for repo := range body {
		if strings.TrimSpace(repo) == "" {
			h.fail(w, http.StatusBadRequest, "takes_unassigned repo must not be empty")
			return
		}
	}
	if h.failed(w, h.config.Store.SetTakes(handle, body)) {
		return
	}
	h.finish(w, nil)
}

// machineViewer is whose machines this request may see: the caller's own
// handle, or the operator's login for the factory's own floor token, which
// carries no profile. It is normalized, and empty when the caller is nobody
// (then no machine is anyone's to show).
func (h *Handler) machineViewer(r *http.Request) string {
	handle, _ := h.callerHandle(r)
	if handle == "" && h.isOperator(r) {
		handle = h.operatorLogin(r)
	}
	// A PERSONAL FACTORY WITH NO GITHUB SEES ITS OWN RUNNER: that runner
	// attached under factory.LocalRunnerHandle (workers.go), so the person on
	// this machine, who has no forge login either, sees the machines as that
	// name. Without it the Computers list was empty while jobs ran.
	if handle == "" && h.mode() == api.FactorySolo && (h.loopbackOwner(r) || h.isOperator(r)) {
		handle = factory.LocalRunnerHandle
	}
	return factory.NormalizeHandle(handle)
}

// machineOwners is every handle whose machines are this caller's own, handle
// first: handle, and for the person at a Personal factory's computer
// ([Handler.onThisComputer], never a session or a token from elsewhere) the
// local runner name too. A RUNNER ATTACHED BEFORE GITHUB WAS CONNECTED KEEPS
// THAT NAME, while the person becomes their login, so without it the Runners
// page was empty while the runner ran their jobs.
func (h *Handler) machineOwners(r *http.Request, handle string) []string {
	owners := []string{}
	if handle = factory.NormalizeHandle(handle); handle != "" {
		owners = append(owners, handle)
	}
	if handle != factory.LocalRunnerHandle && h.mode() == api.FactorySolo && h.onThisComputer(r) {
		owners = append(owners, factory.LocalRunnerHandle)
	}
	return owners
}

// ownerShown is whose a machine registered under handle reads as: the first
// of owners when it is any of them, so one computer registered before and
// after GitHub is one runner under one owner.
func ownerShown(owners []string, handle string) string {
	handle = factory.NormalizeHandle(handle)
	// The organization's server runner is its own owner, never the viewer's.
	if handle != factory.ServerRunnerHandle && len(owners) > 0 && slices.Contains(owners, handle) {
		return owners[0]
	}
	return handle
}
