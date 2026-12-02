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
		hello = withFeature(hello, FeatureFactoryClaimRound)
	}
	return hello
}
