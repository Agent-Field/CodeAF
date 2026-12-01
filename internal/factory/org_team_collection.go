package factory

// OrgTeamCollection groups references to team-owned projects on the Factory.
type OrgTeamCollection struct {
	Organization string   `json:"organization"`
	ID           string   `json:"id"`
	Team         string   `json:"team"`
	Owner        string   `json:"owner"`
	Name         string   `json:"name"`
	Revision     int      `json:"revision"`
	Projects     []string `json:"projects"`
}

type OrgTeamCollections struct {
	Collections []OrgTeamCollection `json:"collections"`
}
