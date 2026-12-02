package appwire

// FeatureFactoryStepCopies is announced in hello when a factory job's steps
// (steps[]) carry copies {done, total}: of the copies a fanned-out step's
// conversation handed out as tasks in its latest round, how many have
// finished. It is absent on a step that handed out none, on a step that does
// not fan out, and on steps recorded before the factory kept it.
const FeatureFactoryStepCopies = "factory.step_copies"

// FeatureFactoryCopyTests is announced in hello when a step's copies carry
// each: [{title, state, tests?}], every copy in the order its conversation
// handed them out, with its plain word and, per test command its worker ran,
// {command, passed, failed, skipped} as that run's own output stated them.
// Receipts, never a verdict; absent on copies recorded before it was kept.
const FeatureFactoryCopyTests = "factory.copy_tests"

func withFactoryStepCopiesFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryStepCopies)
	}
	return hello
}
