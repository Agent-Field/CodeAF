package lease

import (
	"errors"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// errNotAtBudget leaves a job as it is: no longer parked on the cap question,
// or no longer at its budget, by the time its lock was taken.
var errNotAtBudget = errors.New("not waiting at its budget")

// SettleAtBudgetStop settles, under the factory's rule at_budget stop, every
// job already parked on the cap question, as the rule settles a job that
// reaches its budget ([holdAtJobBudget]): stopped, back in Backlog, no
// question, the same log line, and a runner still holding it let go as a
// person's Stop lets it go. The operator's save of the rule calls it once; a
// job settled here is never asked again. It answers how many jobs it stopped.
func (d *Doors) SettleAtBudgetStop() (int, error) {
	items, err := d.desk.store.List()
	if err != nil {
		return 0, err
	}
	stopped := 0
	for _, listed := range items {
		if listed.QKind != "cap" || listed.State != factory.StateNeedsYou {
			continue
		}
		err := d.update(listed.ID, func(doc *document, held *Lease, it *factory.Item, now time.Time) (bool, error) {
			if it.QKind != "cap" || it.State != factory.StateNeedsYou {
				return false, errNotAtBudget
			}
			// The hold is tried on a copy, so a job the rule does not stop is
			// not written at all.
			cp := *it
			if _, stop := holdAtJobBudget(&cp, now, func() bool { return true }); !stop {
				return false, errNotAtBudget
			}
			*it = cp
			delete(doc.Signals, listed.ID)
			if held == nil {
				return true, nil
			}
			stopRelease(doc, *held)
			return true, nil
		})
		if errors.Is(err, errNotAtBudget) {
			continue
		}
		if err != nil {
			return stopped, err
		}
		stopped++
	}
	return stopped, nil
}
