package appwire

// FeatureFactoryRunnerMachine is announced in hello when factory.runners rows
// carry os and cores: the operating system (Go's word, such as linux or
// darwin) and CPU core count the runner's worker said at its newest attach,
// each absent when it said nothing. The engine's own workers say both.
const FeatureFactoryRunnerMachine = "factory.runner_machine"

func withFactoryRunnerMachineFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryRunnerMachine)
	}
	return hello
}
