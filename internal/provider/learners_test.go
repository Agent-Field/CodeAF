package provider

import (
	"testing"

	lanes "github.com/Agent-Field/codeaf/internal/lane"
)

// isolateProvider gives each rig a fresh home and registry as well as fresh
// learners. Resetting the registry alone reloads the previous router's cached
// endpoints for the same model. Do this before NewClient captures the ledgers.
func isolateProvider(t *testing.T) {
	t.Helper()
	forgetLanes(t)
	resetSharedLearners()
	t.Cleanup(resetSharedLearners)
}

// resetSharedLearners forgets what earlier calls taught the process. The quirks
// store must drain its pending writes before a test removes its home (#455).
func resetSharedLearners() {
	sharedVelocity = newVelocityLedger()
	sharedPins = newEndpointPins()
	sharedLimiter = newAdaptiveLimiter()
	quirks.resetForTests()
	lanes.ForgetRefusals()
	forgetRouterGates()
	forgetRetiredPins()
	forgetUncarriedPins()

	// A receipt worker may still hold a reference to the memo's mutex.
	receiptRoutes.mu.Lock()
	clear(receiptRoutes.refused)
	receiptRoutes.mu.Unlock()
}
