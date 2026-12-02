package appwire

// FeatureFactoryStepCopies is announced in hello when a factory job's steps
// (steps[]) carry copies {done, total}: of the copies a fanned-out step's
// conversation handed out as tasks in its latest round, how many have
// finished. It is absent on a step that handed out none, on a step that does
// not fan out, and on steps recorded before the factory kept it.
const FeatureFactoryStepCopies = "factory.step_copies"

func withFactoryStepCopiesFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryStepCopies)
	}
	return hello
}
