package run

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// copiesProgress is the Job.Copies hook of a fanned-out step: it records each
// new reading on the step while it runs this round ([factory.SetStepCopies]).
// A step that does not fan out has no hook.
func (lp *floorLoop) copiesProgress(c *loopCtl, st factory.Stage, index, round int) func(factory.StepCopies) {
	if f := strings.TrimSpace(st.Fanout); f == "" || f == "one" {
		return nil
	}
	return func(copies factory.StepCopies) {
		_ = lp.write(c, func(it *factory.Item) error {
			factory.SetStepCopies(it, index, round, copies)
			return nil
		})
	}
}
