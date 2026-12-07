package appwire

// FeatureFactoryPRReviewComments is announced in hello when each review on a
// job's pull request (pr.reviews[] on factory.job and factory.queue's jobs[])
// carries comments: how many inline comments the reviewer left in that review
// that the factory reads as feedback ("Sam · commented · 2"). Present, zero
// included, only once the pull request's feedback was read and GitHub named
// the review; absent is unknown.
const FeatureFactoryPRReviewComments = "factory.pr_review_comments"

func withFactoryPRReviewCommentsFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryPRReviewComments)
	}
	return hello
}
