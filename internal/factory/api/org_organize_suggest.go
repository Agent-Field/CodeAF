package api

import "time"

// ── AFI'S PROPOSED MOVES (W14) ─────────────────────────────────────────────
//
//	POST /v1/organize/suggest/quote {source}                  -> OrganizeSuggestQuote
//	POST /v1/organize/suggest {source, quote_id, approved}    -> OrganizeSuggestions
//
// One priced, on-request pass of the organization's model over a person's
// unfiled chats and files in their own space, proposing a project for each.
// Nothing moves: each proposal is reviewed and applied through the move and
// link actions, which keep their own access checks.

// OrganizeSuggestRequest names the person's own space, and on the paid call
// the approved quote.
type OrganizeSuggestRequest struct {
	Source   string `json:"source"`
	QuoteID  string `json:"quote_id,omitempty"`
	Approved bool   `json:"approved,omitempty"`
}

// OrganizeSuggestQuote is the price of one pass, before anything is spent.
type OrganizeSuggestQuote struct {
	QuoteID   string    `json:"quote_id"`
	Model     string    `json:"model"`
	USD       float64   `json:"usd"`
	ExpiresAt time.Time `json:"expires_at"`
	// Items and Projects are how many unfiled things and candidate projects
	// the pass would read.
	Items    int `json:"items"`
	Projects int `json:"projects"`
}

// OrganizeSuggestion is one proposed move: a chat moved, or a file linked,
// into To.
type OrganizeSuggestion struct {
	Kind   string `json:"kind" enum:"chat,file"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	To     string `json:"to"`
	ToName string `json:"to_name"`
	Why    string `json:"why,omitempty"`
}

// OrganizeSuggestions are the pass's proposals and what it cost.
type OrganizeSuggestions struct {
	Model       string               `json:"model"`
	USD         float64              `json:"usd"`
	Suggestions []OrganizeSuggestion `json:"suggestions"`
}
