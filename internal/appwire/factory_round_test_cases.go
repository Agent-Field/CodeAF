package appwire

// FeatureFactoryRoundTestCases is announced in hello when a factory job's
// steps[].rounds[] lines carry cases: each test the try's check command
// named ({package?, name, verdict, seconds?, where?}; verdict passed, failed
// or skipped; where a failure's file:line). At most 200 per try, failures
// first; rounds[].tests keeps the whole totals. Absent when the output named
// no test and on tries recorded before the factory kept them.
const FeatureFactoryRoundTestCases = "factory.round_test_cases"

func withFactoryRoundTestCasesFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryRoundTestCases)
	}
	return hello
}
