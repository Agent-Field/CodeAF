package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/searchtext"
)

// OrgLibrarySearchHit locates matches in a Library page's current title and body.
type OrgLibrarySearchHit struct {
	ID             string             `json:"id"`
	Title          string             `json:"title"`
	FromWorkstream string             `json:"from_workstream,omitempty"`
	UpdatedAt      time.Time          `json:"updated_at,omitzero"`
	Matches        []searchtext.Match `json:"matches"`
}

type OrgLibrarySearch struct {
	Pages []OrgLibrarySearchHit `json:"pages"`
}
