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

// FeatureSearchAllSearched is announced when search.all's local groups carry
// searched: how many conversations (agent), crews and tasks the search read
// through. A group whose count is not known exactly (message, job, and every
// organization group) leaves it out.
const FeatureSearchAllSearched = "search.all.searched"

// FeatureOrgWelcomeProvenance is announced when factory.org_welcome carries
// how the caller came in after Got it: invited_by, the invite's workstreams
// and team, and joined_at, with show false. joined_at is the server's proof:
// a server older than the lasting provenance omits it and answers nothing
// after Got it.
const FeatureOrgWelcomeProvenance = "factory.org_welcome.provenance"

// FeatureCreateReads is announced when agents.create takes reads for the
// first message and keeps them as agents.send keeps a later message's.
const FeatureCreateReads = "agents.create.reads"

// withOnboardSearchFeatures announces the onboarding and search facts this
// engine serves.
func withOnboardSearchFeatures(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryAccessModelAccess)
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgWelcomeProvenance)
		}
	}
	if _, ok := e.(MessageSender); ok {
		hello = withFeature(hello, FeatureCreateReads)
	}
	if _, ok := e.(Tidier); ok {
		hello = withFeature(hello, FeatureSearchAllSearched)
		hello = withFeature(hello, FeatureSearchAllAlternatives)
	}
	return hello
}
