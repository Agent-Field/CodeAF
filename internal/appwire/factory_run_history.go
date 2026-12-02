package appwire

// FeatureFactoryRunHistory is announced in hello when factory.queue may carry
// the factory's lifetime run fact for a whole-floor viewer: first_run_at and
// first_run_job, the earliest job run it keeps, and never_run, which says for
// certain that it has never started a job. A factory that cannot say leaves
// all three out, which is "not known", never "never".
const FeatureFactoryRunHistory = "factory.run_history"

func withFactoryRunHistoryFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryRunHistory)
	}
	return hello
}
