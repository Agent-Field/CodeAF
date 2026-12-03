package appwire

// FeatureFactoryStepWhole is announced in hello when each step of a job on
// factory.job and factory.queue's jobs[] that ran carries whole {rounds,
// cost?, wall_ms?}: its rounds summed. cost is every round's spend in this
// run; wall_ms the time the rounds took, start to finish. Each sum is absent
// unless every round behind it is known, and a client never adds the rounds
// up itself.
const FeatureFactoryStepWhole = "factory.step_whole"

func withFactoryStepWholeFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryStepWhole)
	}
	return hello
}
