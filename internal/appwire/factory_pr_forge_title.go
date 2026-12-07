package appwire

// FeatureFactoryPRForgeTitle is announced in hello when a job's pull request
// (pr on factory.job and factory.queue's jobs[]) carries forge_title: its
// title as the forge showed it at the factory's last read, whoever wrote it.
// pr.title keeps meaning a title a public act edited. Absent before the
// factory has read the pull request.
const FeatureFactoryPRForgeTitle = "factory.pr_forge_title"

func withFactoryPRForgeTitleFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryPRForgeTitle)
	}
	return hello
}
