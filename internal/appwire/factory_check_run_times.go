package appwire

// FeatureFactoryCheckRunTimes is announced in hello when each check on a
// job's pull request (pr.check_runs[] and desk.check_runs[]) carries
// started_at and completed_at (RFC 3339): when the forge says the check began
// and finished. Each is absent when the forge gave none (a commit status, a
// check that has not started or finished); a client shows a duration only when
// both are present and never counts one from its own clock.
const FeatureFactoryCheckRunTimes = "factory.check_run_times"

func withFactoryCheckRunTimesFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryCheckRunTimes)
	}
	return hello
}
