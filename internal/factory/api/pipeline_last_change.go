package api

import "time"

// GET /v1/repos/{owner}/{repo}/pipeline/last-change answers who last changed
// the repository's .codeaf/factory.yaml on its default branch, and when: the
// newest commit GitHub lists for that one path, read with the caller's own
// GitHub credential, exactly as edit-source reads. It writes nothing.
//
// State is "file" when the default branch's history touches the file and
// "missing" when it never has (no commit, no author, no time). SHA is the 40-hex
// commit; By is the author's GitHub login when GitHub links one, else "";
// ByName is the commit's author name; At is the author date. A failure is a
// PipelineEditSourceFailure at stage "file".
type PipelineLastChange struct {
	Factory Factory    `json:"factory"`
	Repo    string     `json:"repo"`
	Path    string     `json:"path"`
	State   string     `json:"state" enum:"file,missing"`
	SHA     string     `json:"sha,omitempty"`
	By      string     `json:"by,omitempty"`
	ByName  string     `json:"by_name,omitempty"`
	At      *time.Time `json:"at,omitempty"`
}
