package afibrain

import (
	"errors"
	"strings"
)

// Scope is the privacy wall every brain row carries. It is stamped at ingest
// from the connector's owner and never inferred from content.
type Scope string

// ScopePersonal is the person's own space.
const ScopePersonal Scope = "personal"

const orgPrefix = "org:"

// OrgScope is the scope of one organisation's shared space.
func OrgScope(orgID string) Scope { return Scope(orgPrefix + strings.TrimSpace(orgID)) }

// IsOrg reports whether the scope is an organisation's.
func (s Scope) IsOrg() bool {
	return strings.HasPrefix(string(s), orgPrefix) && len(s) > len(orgPrefix)
}

// OrgID is the organisation id of an org scope, or "".
func (s Scope) OrgID() string {
	if !s.IsOrg() {
		return ""
	}
	return strings.TrimPrefix(string(s), orgPrefix)
}

// Valid reports whether the scope is personal or a named org.
func (s Scope) Valid() bool { return s == ScopePersonal || s.IsOrg() }

// ErrScopeWall refuses a read or write that crosses the personal/org wall.
var ErrScopeWall = errors.New("afibrain: that belongs to another space")

// CanSee reports whether a caller working in space `viewer` may read a row of
// scope `row`. Personal memory never appears in an org space; an org row is
// visible only inside that same org's space. (Personal Afi reads org rows only
// through the person's own org permissions, which the caller checks first and
// then passes the org scope explicitly.)
func CanSee(viewer, row Scope) bool {
	if !viewer.Valid() || !row.Valid() {
		return false
	}
	return viewer == row
}
