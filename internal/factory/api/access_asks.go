package api

// ── Asking for access from a sealed reference ──
//
//	POST   /v1/access/asks          ask for access to {kind, id}; always 202 {sent: true}
//	GET    /v1/access/asks          asks the caller may decide, and their own
//	DELETE /v1/access/asks/{ask}    the asker withdraws, or a sharer closes it
//
// The asker learns nothing: the answer is the same whether the item exists,
// is already readable or is sealed. Granting is the grants route.

// AccessAskNew is POST /v1/access/asks.
type AccessAskNew struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Note string `json:"note,omitempty"`
}

// AccessAskSent answers every ask the same way.
type AccessAskSent struct {
	Sent bool `json:"sent"`
}

// AccessAskList is GET /v1/access/asks.
type AccessAskList struct {
	// ForYou are asks for items the caller may share, with their titles.
	ForYou []AccessAskRow `json:"for_you"`
	// Mine are the caller's own open asks, by kind and id only.
	Mine []AccessAskMine `json:"mine"`
}

// AccessAskRow is an ask a sharer decides.
type AccessAskRow struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Resource string `json:"resource"`
	Title    string `json:"title"`
	By       string `json:"by"`
	ByName   string `json:"by_name,omitempty"`
	Note     string `json:"note,omitempty"`
	At       string `json:"at"`
}

// AccessAskMine is one of the caller's own asks.
type AccessAskMine struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Resource string `json:"resource"`
	At       string `json:"at"`
}

// Bounds on asks.
const (
	AccessAskNoteMost   = 500
	AccessAsksPerPerson = 50
)
