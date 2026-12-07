package factory

// OrgLibraryCollection identifies the organization's shared Library.
const OrgLibraryCollection = "organization-library"

// AgentReadScope restricts an agent's source reads. A present scope is an
// allowlist. The server also applies the scopes of ancestor projects.
type AgentReadScope struct {
	FileIDs       []string `json:"file_ids"`
	RepositoryIDs []string `json:"repository_ids"`
	CollectionIDs []string `json:"collection_ids"`
}
