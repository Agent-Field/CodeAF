package api

// FeatureOrgRunners advertises organization-owned runners: PUT
// /v1/org/runners/{runner} (operator only, team factory) and Runner's
// OrgOwned and OrgName.
const FeatureOrgRunners = "org_runners"

// RunnerOrg is PUT /v1/org/runners/{runner}'s body: whether the runner is
// the organization's (true) or its enroller's own (false).
type RunnerOrg struct {
	Org bool `json:"org"`
}
