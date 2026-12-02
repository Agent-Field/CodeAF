package api

import "time"

type InviteCopy struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

type PersonSessions struct {
	Sessions   []PersonSession `json:"sessions"`
	NextCursor string          `json:"next_cursor,omitempty"`
}

type PersonSession struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// OS is the operating system the sign-in's device label names, or absent.
	OS         string     `json:"os,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	Current    bool       `json:"current"`
	// Network is the coarse network of the sign-in's newest request: an IPv4
	// /24 or IPv6 /48 prefix. Absent until the session is used again.
	Network string `json:"network,omitempty"`
}

type PersonSessionRevoked struct {
	ID string `json:"id"`
}
