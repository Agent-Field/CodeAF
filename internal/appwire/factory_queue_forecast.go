package appwire

// FeatureFactoryQueueForecast is announced when factory.queue carries
// forecast {next_approval?, next_release?}: the approve step a running or
// queued job will likely reach first, and the running job likely to free its
// runner slot first. Every part carries estimate true and its basis; neither
// is a fact, and each is absent when it cannot be reckoned.
const FeatureFactoryQueueForecast = "factory.queue_forecast"

func withFactoryQueueForecastFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryQueueForecast)
	}
	return hello
}
