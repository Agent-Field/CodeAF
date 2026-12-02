package appwire

// ── ONBOARDING AND SEARCH FACTS ─────────────────────────────────────────────
//
// Small facts the onboarding and search screens bind, each announced in hello
// so a desk draws a row only when this engine serves it. Each feature says
// what the engine carries; an absent field is still unknown, never "no".

// FeatureFactoryAccessModelAccess is announced when factory.access_check (and
// its sign-in and cancel siblings) carries factory.model_access through from
// the factory: whose model access agents in the invited organization's
// projects use, "organization" or "member". It is told only for a link the
// factory matched, and a factory older than the field omits it.
const FeatureFactoryAccessModelAccess = "factory.access_check.model_access"

// withOnboardSearchFeatures announces the onboarding and search facts this
// engine serves.
func withOnboardSearchFeatures(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryAccessModelAccess)
	}
	return hello
}
