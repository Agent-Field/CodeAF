package api

import (
	"github.com/Agent-Field/codeaf/internal/factory"
	"time"
)

// Person is GET /v1/people/{handle}; repository facts belong to this viewer.
type Person struct {
	Factory Factory `json:"factory"`
	Handle  string  `json:"handle"`
	factory.GitHubPerson
	factory.ProfileAppearance
	Login string `json:"login"`
	// Kind is "password" for a person who signs in with a username and a
	// password, "github" for a GitHub person; a password person has no
	// GitHub photo, and only a password person can be sent a reset link.
	Kind     string     `json:"kind,omitempty"`
	You      bool       `json:"you"`
	Operator bool       `json:"operator"`
	Status   string     `json:"status"`
	Runners  []Runner   `json:"runners"`
	Sessions []Session  `json:"sessions,omitempty"`
	Role     string     `json:"role"`
	LastSeen *time.Time `json:"last_seen,omitempty"`
	// JoinedAt is when the person first signed in to this organization, off
	// their member record; absent when the record has none (the operator row
	// the server makes up for an empty member list). Hello feature
	// factory.people_joined_at.
	JoinedAt *time.Time `json:"joined_at,omitempty"`
	// Email is the address the person was invited at, from the invite they
	// joined through. It is sent to the organization's operator only, and
	// absent for anyone who joined without an addressed invite. Hello feature
	// org.people_email.
	Email       string      `json:"email,omitempty"`
	TimeZone    *string     `json:"time_zone,omitempty"`
	LocalTime   *string     `json:"local_time,omitempty"`
	Owns        []Ownership `json:"owns"`
	AssignedNow int         `json:"assigned_now,omitempty"`
	WaitingOn   int         `json:"waiting_on,omitempty"`
	Questions   int         `json:"questions,omitempty"`
	Machines    []Machine   `json:"machines"`
}

// Ownership is a pattern in one watched repository's default branch.
type Ownership struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
}
