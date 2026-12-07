package appwire

// FeatureFactoryRoundModelCosts is announced in hello when a factory job's
// steps[].rounds[] lines carry model_costs: what each answering model cost in
// that try ([{model, usd}], dearest first). The models can sum to less than
// the step's cost, whose spend with no known answering model is in the cost
// only. Absent on tries recorded before the factory kept it.
const FeatureFactoryRoundModelCosts = "factory.round_model_costs"

func withFactoryRoundModelCostsFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryRoundModelCosts)
	}
	return hello
}
