package appwire

// FeatureFactoryRoundTests is announced in hello when a factory job's
// steps[].rounds[] lines carry tests: the counts each try's check command
// reported ({command?, passed?, failed?, skipped?}), absent when it named no
// individual outcomes and on tries recorded before the factory kept them.
const FeatureFactoryRoundTests = "factory.round_tests"

func withFactoryRoundTestsFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryRoundTests)
	}
	return hello
}
