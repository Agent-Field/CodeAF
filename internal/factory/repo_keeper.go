package factory

import "time"

// RepoKeep is who keeps a repository on the factory: the operator who
// last turned it on, and when. A repository turned on before the factory
// kept it has none.
type RepoKeep struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}
