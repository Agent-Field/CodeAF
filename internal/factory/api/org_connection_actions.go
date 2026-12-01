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
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	Current    bool       `json:"current"`
}

type PersonSessionRevoked struct {
	ID string `json:"id"`
}
