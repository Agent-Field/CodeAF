package factory

import "errors"

// A step rerun's scope: the person picks This round or From round 1.
const (
	// RerunFromRound runs the step again as its next round, carrying what its
	// earlier tries left for it. It is the scope when none is named.
	RerunFromRound = "round"
	// RerunFromStart runs the step again as its first round ran: the new try
	// carries nothing the step's earlier tries left for it. The earlier tries
	// stay in its history and spend, and the try is numbered on from them.
	RerunFromStart = "start"
)

// RerunFromScopes are the scopes a factory's step rerun takes, in order.
var RerunFromScopes = []string{RerunFromRound, RerunFromStart}

// ErrRerunFrom refuses a scope that is neither.
var ErrRerunFrom = errors.New(`from must be "round" (this round) or "start" (from round 1)`)

// RerunFromKnown says from names a scope; "" is the default, [RerunFromRound].
func RerunFromKnown(from string) bool {
	return from == "" || from == RerunFromRound || from == RerunFromStart
}
