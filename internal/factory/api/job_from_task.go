package api

// FeatureJobFromTask is the GET /v1/features word of a Factory whose new job
// takes from_task ([NewJob.FromTask]): the job takes that task's place in its
// workstream. A Factory that does not list it would make the job and leave
// the task beside it, so an engine sends from_task only to one that does.
const FeatureJobFromTask = "job_from_task"
