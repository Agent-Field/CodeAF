package appwire

// ── the facts a job's page reads, each computed once in the engine ──────────
//
// No methods: factory.queue's jobs[] and factory.job carry these fields, and
// each word says a client may read its fields from this engine. A factory
// older than the word sends none of them, which reads as unknown, never as
// zero (docs/design/app-v3/PROTOCOL.md, "Factory job facts").

// FeatureFactoryJobSource is announced when jobs carry source {name, ref,
// url} (every job: github with `owner/repo#N` and the issue's address, a
// connector's or a trigger's name with the job's key there), repo_url (the
// repository's address read off the forge's own address) and route {rule,
// answer?: {yes, why, model}} (the routing rule that decided the job).
const FeatureFactoryJobSource = "factory.job_source"

// FeatureFactoryJobSteps is announced when jobs carry steps_done and
// steps_total, THE ONE STEP COUNT: the Brief's own counts read the same
// function, and a client says "N of M" from these and from nothing else.
const FeatureFactoryJobSteps = "factory.job_steps"

// FeatureFactoryJobRunsOn is announced when a read job carries runs_on
// {model, from} (its current or next conversation step's model) and each
// unfinished conversation step carries its own: the resolution the runner
// opens the step on, and the rung that named it (step, job, one_model,
// effort, factory, worker, runner).
const FeatureFactoryJobRunsOn = "factory.job_runs_on"

// FeatureFactoryJobMergeOffered is announced when a job carries
// merge_offered_at (RFC 3339): when its manager last offered the person the
// merge of its open pull request again (factory_answer action offer_merge),
// so the job page brings its Merge card up anew. Absent when never re-offered.
const FeatureFactoryJobMergeOffered = "factory.job_merge_offered"

// FeatureFactoryJobApproverPath is announced when a job's needs_you carries
// approver_path beside approver: the step's who_paths path whose approver the
// wait names, so the desk says "waiting on @priya for ledger/" without
// matching paths itself. Absent when the step's own who applies.
const FeatureFactoryJobApproverPath = "factory.job_approver_path"

// FeatureFactoryJobRunnerSlot is announced when a job's read carries
// runner_slot beside runner: which slot of that computer holds the job
// ("Runs on build-02 · slot 3"). Absent when the worker never said.
const FeatureFactoryJobRunnerSlot = "factory.job_runner_slot"

// FeatureFactoryMergeRules is announced when pipeline reads carry
// merge.rules and a job's merge carries its pinned rules and, on an
// automatic merge, run.rule_name: the named rule that let it through.
const FeatureFactoryMergeRules = "factory.merge_rules"

// FeatureFactoryJobRunnerTime is announced when a job carries runner_time
// [{machine?, seconds}]: the wall time runners held it, per machine, each hold
// counted once it ended. Absent for a job none of whose holds has ended since
// the factory began recording it. No price rides on it.
const FeatureFactoryJobRunnerTime = "factory.job_runner_time"

// FeatureFactoryJobAuthorHandle is announced when a job filed from an outside
// source carries author_handle: the member whose confirmed link to the
// author's verified account (org.identity_links) names them. desk.author
// stays the source's own; absent when no confirmed link names the author.
const FeatureFactoryJobAuthorHandle = "factory.job_author_handle"

// FeatureFactoryStepModel is announced when a pipeline step may pin its
// model with the file key `model:`: steps carry pipeline_model, and runs_on
// names the rung pipeline when that pin chose the model.
const FeatureFactoryStepModel = "factory.step_model"

func withFactoryJobFactsFeatures(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryJobSource)
		hello = withFeature(hello, FeatureFactoryJobSteps)
		hello = withFeature(hello, FeatureFactoryJobRunsOn)
		hello = withFeature(hello, FeatureFactoryJobMergeOffered)
		hello = withFeature(hello, FeatureFactoryJobApproverPath)
		hello = withFeature(hello, FeatureFactoryJobRunnerTime)
		hello = withFeature(hello, FeatureFactoryJobRunnerSlot)
		hello = withFeature(hello, FeatureFactoryMergeRules)
		hello = withFeature(hello, FeatureFactoryJobAuthorHandle)
		hello = withFeature(hello, FeatureFactoryStepModel)
		hello = withFeature(hello, FeatureFactoryCopyTests)
	}
	return hello
}
