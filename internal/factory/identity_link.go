package factory

import (
	"regexp"
	"time"
)

// ── A PERSON'S OUTSIDE ACCOUNT, LINKED BY PROOF ─────────────────────────────
//
// An identity link says one outside account (a Slack user, today) belongs to
// one member. It is never claimed by saying so: the member starts a link and
// is given a one-time code, posts that code FROM the outside account where
// the factory's source hears it, and the source's verified sender id becomes
// the link's account. Only then can the same member confirm it. Only the
// member starts or confirms their own link; the member or the operator may
// read and revoke it. An account is linked to at most one member.

// IdentityLinkProviders are the outside accounts a link can prove: the
// sources whose events carry a sender id the source itself verified.
var IdentityLinkProviders = []string{"slack"}

// IdentityLinkTTL is how long a started link waits for its code and for its
// member's confirmation.
const IdentityLinkTTL = 30 * time.Minute

// IdentityLinkCodeAlphabet is the code's letters: no 0/o or 1/i/l to misread.
const IdentityLinkCodeAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// IdentityLinkCode finds a link code in a message's words.
var IdentityLinkCode = regexp.MustCompile(`\bcodeaf-link-[a-hjkmnp-z2-9]{10}\b`)

// Identity link states.
const (
	// IdentityLinkPending waits for the code to arrive from the account.
	IdentityLinkPending = "pending"
	// IdentityLinkProven has the account the code came from, waiting for
	// its member to confirm it is theirs.
	IdentityLinkProven = "proven"
	// IdentityLinkLinked is confirmed: the account is the member's.
	IdentityLinkLinked = "linked"
)

// IdentityLinkProofPostedCode is the proof of a link whose code was posted
// from the account.
const IdentityLinkProofPostedCode = "posted_code"

// IdentityLink is one member's link to one outside account. Account is the
// provider's own verified id (for Slack, "<workspace id>:<user id>"), empty
// until the code arrives. ExpiresAt bounds a link that is not yet linked.
type IdentityLink struct {
	ID        string     `json:"id"`
	Handle    string     `json:"handle"`
	Provider  string     `json:"provider"`
	Account   string     `json:"account,omitempty"`
	State     string     `json:"state"`
	Proof     string     `json:"proof"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	ProvenAt  *time.Time `json:"proven_at,omitempty"`
	LinkedAt  *time.Time `json:"linked_at,omitempty"`
}

// IdentityLinkStarted is a started link and the one-time code to post from
// the account. The code is shown once and kept only as a hash.
type IdentityLinkStarted struct {
	Link IdentityLink `json:"link"`
	Code string       `json:"code"`
}

// IdentityLinks is one member's links.
type IdentityLinks struct {
	Links []IdentityLink `json:"links"`
}
