package serve

import (
	"fmt"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

type machineCapacity struct {
	owner, machine string
	slots, used    int
	attached       time.Time
}

// Read once alongside presence. Registrations are per execution slot, while
// capacity belongs to a computer: never add a computer's limit once per credential.
func (h *Handler) executionCapacity(held []lease.Lease) []machineCapacity {
	if h.workers == nil {
		return nil
	}
	now := h.clock()
	offlineAfter := h.runnerOfflineAfter()
	by := map[string]machineCapacity{}
	snapshot := h.workers.capacity.Load()
	if snapshot == nil {
		return nil
	}
	for _, row := range snapshot.rows {
		if row.asleep || row.needs || row.last.IsZero() || !now.Before(row.last.Add(offlineAfter)) {
			continue
		}
		key := row.owner + "\x00" + row.machine
		current, found := by[key]
		if !found || row.attached.After(current.attached) {
			by[key] = machineCapacity{owner: row.owner, machine: row.machine, slots: grantedRunnerSlots(row.slots), attached: row.attached}
		}
	}
	for _, hold := range held {
		key := hold.Handle + "\x00" + hold.Machine
		if current, found := by[key]; found {
			current.used++
			by[key] = current
		}
	}
	out := make([]machineCapacity, 0, len(by))
	for _, current := range by {
		out = append(out, current)
	}
	return out
}

// Only the job owner's live computers can establish that capacity is full.
// Unknown ownership, offline machines and an available slot never claim a limit
// is the cause. Existing worktree affinity must keep the job on its computer.
func presentQueuedCapacity(job *api.Job, machines []machineCapacity) {
	if job.State != api.StateQueued || job.AssignedTo == "" {
		return
	}
	used, slots := 0, 0
	for _, machine := range machines {
		if machine.owner != job.AssignedTo || (job.Runner != "" && job.Runner != machine.machine) {
			continue
		}
		if machine.used < machine.slots {
			return
		}
		used += machine.used
		slots += machine.slots
	}
	if slots > 0 {
		job.StatePresentation = api.StatePresentation{Kind: "waiting_for_capacity", Title: "Waiting for capacity", Detail: fmt.Sprintf("Waiting for capacity · %d/%d execution slots in use. %s", used, slots, api.ConcurrencySettingsHint)}
	}
}

// Capacity readers use immutable value fields published under the service
// lock after registry changes. Timeouts and lease usage are evaluated afresh
// on every read, so a saved snapshot cannot keep an offline runner online.
type capacityRow struct {
	owner, machine string
	slots          int
	last, attached time.Time
	asleep, needs  bool
}
type capacityWorkers struct{ rows []capacityRow }

func (s *workerService) publishCapacityLocked() {
	s.capacityRegistryReads.Add(1)
	rows := make([]capacityRow, 0, len(s.credentials))
	for _, row := range s.credentials {
		rows = append(rows, capacityRow{owner: row.Worker.Handle, machine: row.Worker.Machine, slots: row.Slots, last: row.Last, attached: row.Attached, asleep: row.Asleep, needs: row.Needs != ""})
	}
	s.capacity.Store(&capacityWorkers{rows: rows})
}
