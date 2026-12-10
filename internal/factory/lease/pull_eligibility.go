package lease

import (
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// HasEligibleWork is a conservative read-only admission check. A false answer
// lets an idle pull wait without taking the spending-policy or claims lock.
// A true answer reserves nothing: PullWithSpendAdmission rechecks everything
// under the existing locks, including policy, capacity and the job document.
func (d *Desk) HasEligibleWork(worker Worker, allowOrg bool) (bool, error) {
	worker.Handle = factory.NormalizeHandle(worker.Handle)
	worker.Machine = strings.TrimSpace(worker.Machine)
	held, err := d.Live()
	if err != nil {
		return false, err
	}
	full, busy := workerCapacity(worker, held)
	if busy {
		return false, ErrWorkerBusy
	}
	b, err := d.store.SharedBoard()
	if err != nil {
		return false, err
	}
	occupied := make(map[int]bool, len(held))
	for _, l := range held {
		occupied[l.Job] = true
	}
	for _, it := range b.Issues {
		if !occupied[it.ID] && eligible(it, worker) && (!full || overLimit(it)) && (allowOrg || owesStop(it)) {
			return true, nil
		}
	}
	if full {
		return false, ErrWorkerBusy
	}
	return false, nil
}

func workerCapacity(worker Worker, held []Lease) (full, busy bool) {
	pool := append([]string{worker.Handle}, worker.Owners...)
	for i := range pool {
		pool[i] = factory.NormalizeHandle(pool[i])
	}
	occupied := 0
	for _, l := range held {
		if worker.Machine != "" && l.Machine == worker.Machine && slices.Contains(pool, factory.NormalizeHandle(l.Handle)) {
			occupied++
		}
		if l.Worker == worker.ID {
			busy = true
		}
	}
	return worker.Slots > 0 && occupied >= worker.Slots, busy
}
