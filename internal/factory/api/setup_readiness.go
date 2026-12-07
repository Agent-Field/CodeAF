package api

import "time"

// FactorySetupReadiness combines the authenticated repository and runner
// reads. AvailableRepos is from the source's last successful repository read;
// an absent read time means reachability is unknown.
type FactorySetupReadiness struct {
	WatchedRepos        []string   `json:"watched_repos"`
	AvailableRepos      *[]string  `json:"available_repos,omitempty"`
	AvailableReadAt     *time.Time `json:"available_read_at,omitempty"`
	OnlineRunners       *int       `json:"online_runners,omitempty"`
	RunnersNeedProvider *int       `json:"runners_need_provider,omitempty"`
}
