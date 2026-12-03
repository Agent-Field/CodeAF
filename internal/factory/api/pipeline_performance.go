package api

// PipelineRecords is GET /v1/pipelines/performance: each pipeline's record
// over a range of the factory's own calendar days, from and to inclusive (at
// most [factory.SpendDaysMax] days), for the repositories the caller can read.
//
// A JOB COUNTS ON THE DAY IT ENDED: when it was closed, or, with no close time
// kept, when its run ended or it last changed. A job that has not ended is in
// no line, and neither is a job with no recorded pipeline (one made before the
// factory kept the name, or an AgentField run). A pipeline is named by its
// repository and its name, because each repository keeps its own pipeline
// file. The record is of the pipeline's name, not of one version of its file:
// the factory keeps no version of a repository's file on the job.
//
// Pipelines is sorted by repository, then name, and is [] when no job ended.
// Unlike the queue's [PipelinePerformance], which reads every latest run
// ever kept, it covers a range of days and says how the jobs ended.
type PipelineRecords struct {
	From      string           `json:"from"`
	To        string           `json:"to"`
	TimeZone  string           `json:"time_zone,omitempty"`
	Pipelines []PipelineRecord `json:"pipelines"`
}

// PipelineRecord is one pipeline's line.
//
// Ended counts every job of the pipeline that ended in the range; Merged and
// Answered are those whose pull request merged and those that ended with an
// answer and no pull request, so a merge rate is Merged out of Ended less
// Answered. MedianCostUSD is the median of each ended job's whole spend over
// the CostJobs jobs that spent anything, and absent when none did.
// MedianProofSeconds is the median time from a run's start to its step named
// proof finishing, over the ProofJobs ended jobs whose last run finished one,
// and absent when none did. Stops are where the other jobs ended.
type PipelineRecord struct {
	Repo               string         `json:"repo"`
	Pipeline           string         `json:"pipeline"`
	Ended              int            `json:"ended"`
	Merged             int            `json:"merged"`
	Answered           int            `json:"answered,omitempty"`
	MedianCostUSD      float64        `json:"median_cost_usd,omitempty"`
	CostJobs           int            `json:"cost_jobs,omitempty"`
	MedianProofSeconds int64          `json:"median_proof_seconds,omitempty"`
	ProofJobs          int            `json:"proof_jobs,omitempty"`
	Stops              []PipelineStop `json:"stops"`
}

// PipelineStop is a step where ended jobs stopped without merging or
// answering, and how they ended there (the job's done_how: stopped, dropped,
// closed or closed_locally). Step is the step that failed, or else the step
// the run was on. A job that ended before its run reached a step is in no
// stop. Stops are most jobs first, then by step and how; [] is none.
type PipelineStop struct {
	Step string `json:"step"`
	How  string `json:"how"`
	Jobs int    `json:"jobs"`
}
