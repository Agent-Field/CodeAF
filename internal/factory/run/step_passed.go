package run

import "github.com/Agent-Field/codeaf/internal/factory"

// finishByRule marks phase i done because st's until rule is met by the
// round it kept, and records that the rule passed it
// ([factory.StampRulePass]).
func (lp *floorLoop) finishByRule(c *loopCtl, i int, name string, st factory.Stage) bool {
	if !lp.finish(c, i, name, "") {
		return false
	}
	_ = lp.write(c, func(it *factory.Item) error {
		factory.StampRulePass(it, i, st)
		return nil
	})
	return true
}
