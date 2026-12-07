package appwire

// FeatureFactoryStepCheckResults is announced in hello when a factory job's
// steps (steps[]) carry check_results {passed, failed, checks}: the
// verification checks the step ran and saw end in its latest round, each with
// how it ended. Absent on a step that ended none and on steps recorded
// before the factory kept it.
const FeatureFactoryStepCheckResults = "factory.step_check_results"

func withFactoryStepCheckResultsFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryStepCheckResults)
	}
	return hello
}
