package api

import "github.com/Agent-Field/codeaf/internal/factory"

type Follow struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	ParentID     string `json:"parent_id"`
	Following    bool   `json:"following"`
	Rev          int    `json:"rev"`
	FollowedRev  *int   `json:"followed_rev,omitempty"`
	ReadPosition int64  `json:"read_position"`
}

type Follows struct {
	Follows []Follow `json:"follows"`
}

type FollowChanges struct {
	Follow
	Changes []factory.WorkstreamTaskEvent `json:"changes"`
}
