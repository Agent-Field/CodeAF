package appwire

// FeatureFactoryJiraReadEvery is announced in hello when factory.jira_status
// carries read_every_seconds, how long the factory's own poll waits between
// reads of Jira while it runs.
const FeatureFactoryJiraReadEvery = "factory.jira_read_every"

func withFactoryJiraReadEveryFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(FactoryJira); ok {
		hello = withFeature(hello, FeatureFactoryJiraReadEvery)
	}
	return hello
}
