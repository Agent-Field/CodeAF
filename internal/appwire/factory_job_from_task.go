package appwire

// FeatureFactoryJobFromTask is announced in hello when factory.job_create
// takes from_task: a task of the job's workstream that the new job takes the
// place of. The job's task keeps the task's owner, waits, due date, heading
// and thread, and what waited on the task waits on the job. Only someone who
// may change who does the task hands it (forbidden otherwise), a task that
// runs or is done is a conflict, and every refusal comes before the job is
// made. A factory too old to hand a task over is refused as too old before
// anything is sent.
const FeatureFactoryJobFromTask = "factory.job_from_task"

func withFactoryJobFromTaskFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryJobFromTask)
	}
	return hello
}
