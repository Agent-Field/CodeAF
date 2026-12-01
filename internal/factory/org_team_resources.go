package factory

import "strings"

// OrgTeamResourcePolicy restricts team-owned projects without granting access.
// Missing resource kinds retain their ordinary access checks.
type OrgTeamResourcePolicy struct {
	Revision int                 `json:"revision"`
	Allowed  map[string][]string `json:"allowed"`
}

type OrgTeamResources struct {
	Team         string                `json:"team"`
	Capabilities map[string]bool       `json:"capabilities"`
	Effective    OrgTeamResourcePolicy `json:"effective"`
}

func (p OrgTeamResourcePolicy) Allows(kind, id string) bool {
	ids, restricted := p.Allowed[kind]
	if !restricted {
		return true
	}
	for _, allowed := range ids {
		if allowed == id {
			return true
		}
	}
	return false
}

// OrgPipelineResourceID scopes a pipeline name to its repository. Empty
// names and the ambiguous default alias cannot match an allowlist.
func OrgPipelineResourceID(repo, name string) string {
	if repo == "" || name == "" || name == "default" {
		return ""
	}
	return OrgRepositoryResourceID(repo) + ":" + name
}

func OrgRepositoryResourceID(repo string) string {
	return strings.ToLower(strings.TrimSpace(repo))
}
