package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/executor"
)

// needWholeFence skips a test that runs a factory step on a computer that
// cannot apply a factory step's whole fence. There a factory step is refused
// before any command runs (executor.StoreFenceEnforceable), which is the
// product's answer and is what TestAFactoryStepRefusesWhereOnlyPartOfTheFenceApplies
// holds; a step's other behaviour can only be seen where the whole fence holds.
func needWholeFence(t *testing.T) {
	t.Helper()
	probe := &executor.Fence{Closed: []string{t.TempDir()}}
	if err := executor.StoreFenceEnforceable(probe); err != nil {
		t.Skipf("this computer cannot apply a factory step's whole fence, so a factory step is refused here: %v", err)
	}
}
