package factory

// PersonRole is one organization member's role, as the operator named it.
// "admin" may name another member's role; "member" may not. The operator's own
// role is "owner" and is not stored here.
type PersonRole struct {
	Role      string `json:"role"`
	UpdatedBy string `json:"updated_by,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}
