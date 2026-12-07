package appwire

// FeatureFactoryJobWorkstream is announced in hello when factory.job carries
// workstream {id, name, task?}: the workstream the job belongs to and its
// task id there (`job:<n>`), absent when the workstream hid that task. Absent
// for a job outside every workstream or one whose workstream the caller may
// not view. factory.queue's jobs do not carry it.
const FeatureFactoryJobWorkstream = "factory.job_workstream"

func withFactoryJobWorkstreamFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryJobWorkstream)
	}
	return hello
}
