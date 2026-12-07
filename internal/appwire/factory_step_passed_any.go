package appwire

// FeatureFactoryStepPassedAny is announced in hello when a factory job's
// steps carry passed on every step kind, not only on approve steps: a step
// its own until rule passed carries passed {by: "rule", rule}, and a step
// taken as it stands at the accept door carries passed {by, handle?, why?,
// accepted: true}. It is absent where nothing recorded what passed the step,
// such as steps that finished before the factory kept it.
const FeatureFactoryStepPassedAny = "factory.step_passed_any"

func withFactoryStepPassedAnyFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryStepPassedAny)
	}
	return hello
}
