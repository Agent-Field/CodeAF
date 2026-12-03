package api

// FeatureRepoBranchPrefix is in the factory's features when queue repositories
// carry branch_prefix and PUT /v1/repos/{owner}/{repo}/branch-prefix sets it.
const FeatureRepoBranchPrefix = "repo_branch_prefix"

// RepoBranchPrefix is the body of PUT /v1/repos/{owner}/{repo}/branch-prefix,
// the operator's only: the start of every new job branch on the repository
// ("fx" or "fx/"), or "" for the factory's default. Prefix is required; a
// body without it is refused rather than read as the default.
type RepoBranchPrefix struct {
	Prefix *string `json:"prefix"`
}

// RepoBranchPrefixSet is what the factory kept: the repository and its
// prefix with its slash ("fx/"), "" for the default.
type RepoBranchPrefixSet struct {
	Repo   string `json:"repo"`
	Prefix string `json:"prefix"`
}

// RepoRemoved is the answer of DELETE /v1/repos/{owner}/{repo}: the repository
// the operator removed from the factory, spelled as the factory kept it.
type RepoRemoved struct {
	Repo    string `json:"repo"`
	Removed bool   `json:"removed"`
}
