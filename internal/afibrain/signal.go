package afibrain

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// Source names. Plugins add their own ("mcp:linear").
const (
	SourceGmail          = "gmail"
	SourceCalendar       = "gcal"
	SourceSlack          = "slack"
	SourceGitHub         = "github"
	SourceWorkAFTask     = "workaf.task"
	SourceWorkAFFactory  = "workaf.factory"
	SourceWorkAFChat     = "workaf.chat"
	SourceWorkAFAutomate = "workaf.automation"
)

// MaxSignalBody caps the redacted body kept in the episodic log.
const MaxSignalBody = 8 << 10

// Link is a named pointer to where a signal or fact came from. Label names
// what it is ("the airline's cancellation mail"), never "here" or a bare URL.
type Link struct {
	Label  string `json:"label"`
	Target string `json:"target"`
}

// Signal is one normalized event from any source.
type Signal struct {
	ID         string    `json:"id"`
	Source     string    `json:"source"`
	ExternalID string    `json:"externalId"`
	Version    string    `json:"version,omitempty"`
	Scope      Scope     `json:"scope"`
	Owner      string    `json:"owner"`
	OccurredAt time.Time `json:"occurredAt"`
	ReceivedAt time.Time `json:"receivedAt"`
	ThreadKey  string    `json:"threadKey,omitempty"`
	Actors     []string  `json:"actors,omitempty"`
	Subject    string    `json:"subject,omitempty"`
	Body       string    `json:"body,omitempty"`
	Links      []Link    `json:"links,omitempty"`
	// Headers is a small allow-listed subset (List-Unsubscribe, Precedence,
	// Gmail category) the free rules filter reads.
	Headers map[string]string `json:"headers,omitempty"`
}

// IdemKey makes delivery idempotent: re-delivery, re-poll and replay of the
// same source event at the same version is one row.
func (s Signal) IdemKey() string {
	h := sha256.Sum256([]byte(s.Source + "\x00" + s.ExternalID + "\x00" + s.Version))
	return hex.EncodeToString(h[:])
}
