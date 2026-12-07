package api

// FeatureMergeRules advertises named merge rules: a pipeline file's
// merge.rules, read back as MergeBlock.Rules and pinned on a job as
// JobMerge.Rules, and JobMergeRun.RuleName naming the rule that let an
// automatic merge through.
const FeatureMergeRules = "merge_rules"
