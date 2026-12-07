package api

import "github.com/Agent-Field/codeaf/internal/factory/store"

// Team is one group of people inside an organization, as GET /v1/teams and
// every team write answer it. It is the shape the organization keeps.
type Team = store.Team

// Teams is GET /v1/teams: every team in the organization. Every member sees
// every team's name and members.
type Teams struct {
	Teams []Team `json:"teams"`
}

// TeamIntake is the body of PUT /v1/teams/{id}/intake and a team's intake:
// an empty workstream takes requests no more.
type TeamIntake = store.TeamIntake

// TeamName is the body of POST /v1/teams and PATCH /v1/teams/{id}.
type TeamName struct {
	Name string `json:"name"`
}

// TeamAbout is PUT /v1/teams/{id}/about: the team's one-line description and
// its lead (a member's handle; "" for none). Both are replaced.
type TeamAbout struct {
	Description string `json:"description"`
	Lead        string `json:"lead"`
}

// TeamDescriptionMost is the longest team description, in characters.
const TeamDescriptionMost = 200

// TeamChangedKind is the live event kind sent after any change to a team,
// with [OrgChanged] as its data, so a desk refreshes without polling.
const TeamChangedKind = "team.changed"

// OrgChanged is the data of an organization's change events: what kind of
// thing changed and its id. The desk reads it again by id.
type OrgChanged struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	// By is the handle of the person who made the change, stamped by the
	// server from the sign-in; empty only for a change no person made.
	By string `json:"by,omitempty"`
}
