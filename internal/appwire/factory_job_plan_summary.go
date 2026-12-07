package appwire

// FeatureFactoryJobPlanSummary is announced in hello when jobs on
// factory.job and factory.queue carry plan_summary: the one line the job's
// finished plan opens with, as the plan wrote it, cut to one row. Absent
// exactly where planned_files is for want of a finished plan, and for a plan
// that wrote no words.
const FeatureFactoryJobPlanSummary = "factory.job_plan_summary"

func withFactoryJobPlanSummaryFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryJobPlanSummary)
	}
	return hello
}
