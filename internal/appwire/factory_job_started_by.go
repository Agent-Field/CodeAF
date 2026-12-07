package appwire

// FeatureFactoryJobStartedBy is announced in hello when a factory job's desk
// (factory.job, and the queue's rows) carries started_by {by, how, at}: the
// job's latest start, who it was made for and how (hand, manager, rule,
// routing, allowance, schedule). Absent on a job not started since the
// factory began keeping it.
const FeatureFactoryJobStartedBy = "factory.job_started_by"

func withFactoryJobStartedByFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryJobStartedBy)
	}
	return hello
}
