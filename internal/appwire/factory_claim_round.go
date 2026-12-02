package appwire

// ── factory.claim_round: which round reported each proof claim ─────────────
//
// No method: a job's `claims` rows carry `round`, the round of the step that
// reported the claim (from 1). The sheet still keeps one row per claim; a
// later round's report replaces the row and its round. Absent is a claim
// recorded before rounds were kept, or a factory older than this word.

// FeatureFactoryClaimRound is announced by an engine whose factory stamps
// claim rounds.
const FeatureFactoryClaimRound = "factory.claim_round"

func withFactoryClaimRoundFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(withFeature(withFeature(hello, FeatureFactoryClaimRound), FeatureFactorySourceReads), FeatureFactorySourceWeek)
		hello = withFeature(hello, FeatureFactoryRunnerMachine)
		hello = withFeature(hello, FeatureFactoryRepoLanguage)
	}
	return hello
}

// FeatureFactorySourceReads says a queue's sources and factory.jira_status
// carry reads: the newest completed reads, newest first.
const FeatureFactorySourceReads = "factory.source_reads"

// FeatureFactorySourceWeek says a queue's sources and factory.jira_status
// carry week: this UTC week's reads, listed entries, jobs and waiting.
const FeatureFactorySourceWeek = "factory.source_week"

// FeatureFactoryRunnerMachine says runner rows carry os and cores.
const FeatureFactoryRunnerMachine = "factory.runner_machine"

// FeatureFactoryRepoLanguage says factory.repos available rows carry
// language, GitHub's primary language.
const FeatureFactoryRepoLanguage = "factory.repo_language"
