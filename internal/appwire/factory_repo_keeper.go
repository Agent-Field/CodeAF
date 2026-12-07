package appwire

// FeatureFactoryRepoKeeper is announced in hello when factory.queue's repos
// carry keeper {by, at}: the operator who last turned the repository on.
const FeatureFactoryRepoKeeper = "factory.repo_keeper"

func withFactoryRepoKeeperFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryRepoKeeper)
	}
	return hello
}
