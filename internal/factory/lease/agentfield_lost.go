package lease

import (
	"errors"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

// EndLostAgentFieldRun reconciles a startup reading under both locks. A run
// that progressed since the read is left for its current follower to finish.
func (d *Doors) EndLostAgentFieldRun(id int, step string, seen factory.AgentFieldRun, words string) (bool, error) {
	ended := false
	unchanged := errors.New("the AgentField run moved before reconciliation")
	err := d.update(id, func(doc *document, held *Lease, it *factory.Item, now time.Time) (bool, error) {
		current := factory.AgentFieldRunOf(*it, step)
		if current == nil || current.ExecutionID != seen.ExecutionID || current.ProgressKey != seen.ProgressKey || !current.ProgressAt.Equal(seen.ProgressAt) || factory.JobState(*it) == "done" {
			return false, unchanged
		}
		if !run.EndLostAgentFieldRun(it, step, seen.ExecutionID, words, now) {
			return false, unchanged
		}
		ended = true
		if held != nil {
			withdraw(doc, *held)
		}
		delete(doc.Signals, id)
		return held != nil, nil
	})
	if errors.Is(err, unchanged) {
		err = nil
	}
	return ended, err
}
