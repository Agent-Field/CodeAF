package appwire

// FeatureFactoryRoundSentBackBy is announced in hello when a factory job's
// step rounds (steps[].rounds[]) carry sent_back_by: the name of the step
// that sent that try's work back for another round (an approve step answered
// no, or a failing check sent it back). The line is absent on a try nothing
// sent back and on tries recorded before the factory kept it; a surface never
// guesses it from the summary.
const FeatureFactoryRoundSentBackBy = "factory.round_sent_back_by"

func withFactoryRoundSentBackByFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryRoundSentBackBy)
	}
	return hello
}
