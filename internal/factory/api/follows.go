package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

type Follow struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	ParentID     string `json:"parent_id"`
	Following    bool   `json:"following"`
	Rev          int    `json:"rev"`
	FollowedRev  *int   `json:"followed_rev,omitempty"`
	ReadPosition int64  `json:"read_position"`
}

type Follows struct {
	Follows []Follow `json:"follows"`
}

type FollowChanges struct {
	Follow
	Changes []factory.WorkstreamTaskEvent `json:"changes"`
}

type FollowSummaryQuoteRequest struct {
	Model string `json:"model"`
}

type FollowSummaryQuote struct {
	Version   int       `json:"version,omitempty"`
	QuoteID   string    `json:"quote_id"`
	Rev       int       `json:"rev"`
	Model     string    `json:"model"`
	USD       float64   `json:"usd"`
	ExpiresAt time.Time `json:"expires_at"`
}

type FollowSummaryGet struct {
	QuoteID  string `json:"quote_id"`
	Approved bool   `json:"approved"`
}

type FollowSummaryResult struct {
	Version int     `json:"version,omitempty"`
	Rev     int     `json:"rev"`
	Model   string  `json:"model"`
	Prose   string  `json:"prose"`
	USD     float64 `json:"usd"`
}

type ObjectFollowSet struct {
	TaskFollow
	Seen         bool `json:"seen,omitempty"`
	SeenPosition *int `json:"seen_position,omitempty"`
}

type FollowObjectChange struct {
	Rev     int    `json:"rev"`
	Version int    `json:"version,omitempty"`
	At      string `json:"at"`
	Kind    string `json:"kind"`
}

type FollowObjectChanges struct {
	Follow
	CurrentPosition int                  `json:"current_position"`
	Changes         []FollowObjectChange `json:"changes"`
}
