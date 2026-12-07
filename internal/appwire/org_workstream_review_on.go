package appwire

// FeatureOrgWorkstreamReviewOn says a workstream carries review_on and
// factory.org_workstream_update sets it.
const FeatureOrgWorkstreamReviewOn = "org_workstream_review_on"

func init() { work2Features = append(work2Features, FeatureOrgWorkstreamReviewOn) }
