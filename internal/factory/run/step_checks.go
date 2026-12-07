package run

import "github.com/Agent-Field/codeaf/internal/factory"

// checksProgress is the Job.Checks hook: it records each new reading of the
// step's ended checks while it runs this round ([factory.SetStepChecks]).
func (lp *floorLoop) checksProgress(c *loopCtl, index, round int) func(factory.StepChecks) {
	return func(checks factory.StepChecks) {
		_ = lp.write(c, func(it *factory.Item) error {
			factory.SetStepChecks(it, index, round, checks)
			return nil
		})
	}
}
