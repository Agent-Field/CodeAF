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
	// FollowedAt is when the follow started (RFC 3339); empty for a follow
	// kept before the engine recorded it.
	FollowedAt string `json:"followed_at,omitempty"`
	// FollowedBy is the handle of the person who started the follow. Only a
	// signed-in person starts their own follow: no agent or rule does.
	FollowedBy string `json:"followed_by,omitempty"`
}

type Follows struct {
	Follows []Follow `json:"follows"`
}

type FollowChanges struct {
	Follow
	Changes []factory.WorkstreamTaskEvent `json:"changes"`
}

// FollowSummaryDraft is the editor's plain-text snapshot at its live journal head.
type FollowSummaryDraft struct {
	DraftRevision *int64  `json:"draft_revision,omitempty"`
	DraftText     *string `json:"draft_text,omitempty"`
}

type FollowSummaryQuoteRequest struct {
	FollowSummaryDraft
	Model string `json:"model"`
}

type FollowSummaryQuote struct {
	DraftRevision *int64    `json:"draft_revision,omitempty"`
	Version       int       `json:"version,omitempty"`
	QuoteID       string    `json:"quote_id"`
	Rev           int       `json:"rev"`
	Model         string    `json:"model"`
	USD           float64   `json:"usd"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type FollowSummaryGet struct {
	FollowSummaryDraft
	QuoteID  string `json:"quote_id"`
	Approved bool   `json:"approved"`
}

type FollowSummaryResult struct {
	DraftRevision *int64  `json:"draft_revision,omitempty"`
	Version       int     `json:"version,omitempty"`
	Rev           int     `json:"rev"`
	Model         string  `json:"model"`
	Prose         string  `json:"prose"`
	USD           float64 `json:"usd"`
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
	// By is who saved a page or document version, as the version records
	// it. Absent on an "updated" change, which no single writer made.
	By string `json:"by,omitempty"`
	// Subject says what the version is called ("Priya edited Price
	// table"); Reason is the version's own word (hello
	// follow_change_actor). Absent on a project's "updated" row.
	Subject string `json:"subject,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// FollowActivity is one recorded change to a followed project, as the
// organization's record has it and as the caller may read it: who, the verb
// ("added task", "restored page") and its detail.
type FollowActivity struct {
	At     string `json:"at"`
	By     string `json:"by,omitempty"`
	Verb   string `json:"verb"`
	Detail string `json:"detail,omitempty"`
}

// FollowActivityMost bounds a project's activity list.
const FollowActivityMost = 50

type FollowObjectChanges struct {
	Follow
	CurrentPosition int                  `json:"current_position"`
	Changes         []FollowObjectChange `json:"changes"`
	// Activity is, on a followed project, its recorded changes of the last
	// 14 days, newest first, at most [FollowActivityMost] (hello
	// follow_change_actor); the desk keeps those after the last look.
	Activity []FollowActivity `json:"activity,omitempty"`
}
