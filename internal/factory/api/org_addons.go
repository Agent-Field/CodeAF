package api

// ── ORGANIZATION ADD-ONS ───────────────────────────────────────────────────
//
// An organization can announce operator-configured add-on web apps to its
// signed-in members on GET /v1/org and mint short-lived, single-use handoff
// codes so an add-on can establish its own session without ever seeing the
// member's organization session credential.

// OrgAddon is one web application announced by an organization to its
// signed-in members.
type OrgAddon struct {
	ID   string `json:"id" yaml:"id"`
	Name string `json:"name" yaml:"name"`
	Icon string `json:"icon,omitempty" yaml:"icon,omitempty"`
	URL  string `json:"url" yaml:"url"`
}

// OrgAddonCode is POST /v1/addons/{id}/code: a short-lived, single-use handoff
// code bound to one add-on and the caller's live session.
type OrgAddonCode struct {
	Code      string `json:"code"`
	ExpiresIn int    `json:"expires_in"`
	Origin    string `json:"origin"`
}

// OrgAddonRedeemRequest is POST /v1/addons/redeem.
type OrgAddonRedeemRequest struct {
	AddonID string `json:"addon_id"`
	Code    string `json:"code"`
}

// OrgAddonRedeemResponse is the member identity returned by POST /v1/addons/redeem.
type OrgAddonRedeemResponse struct {
	Handle    string   `json:"handle"`
	Name      string   `json:"name"`
	AvatarURL string   `json:"avatar_url"`
	Role      string   `json:"role"`
	Teams     []string `json:"teams"`
}
