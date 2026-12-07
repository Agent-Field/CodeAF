package appwire

// FeatureFactoryJobHeldByPerson is announced in hello when a queued job a
// person holds (held: true) carries held_by_person {handle, since}: who held it
// where it is, and when. It is a person's hold, apart from held_by, a
// computer's lease. Absent unless the job is held in the queue now and the
// factory kept who held it; a resume or Start now takes it down.
const FeatureFactoryJobHeldByPerson = "factory.job_held_by_person"

func withFactoryJobHeldByPersonFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryJobHeldByPerson)
	}
	return hello
}
