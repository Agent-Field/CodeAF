package sim

import (
	"fmt"
	"strings"
	"time"
)

// Policy names.
const (
	PolicyResponsive = "responsive"
	PolicySlow       = "slow"
	PolicyIgnore     = "ignore"
	PolicyDismiss    = "dismiss"
	PolicyRename     = "rename"
	PolicyMove       = "move"
	PolicyDecline    = "decline"
)

// FamilyDigest is the kind family of the community digest, the one the
// dismiss policy teaches Afi to quiet.
const FamilyDigest = "newsletter_digest"

const (
	answerFast = 40 * time.Minute // within the hour
	answerSlow = 26 * time.Hour   // a day later

	channelAccept  = "accept"
	channelDecline = "decline"
	channelIgnore  = "ignore"
)

// Policy is a simulated person: how they answer Asks, what they dismiss and
// what they do with channel proposals. The oracle follows the policy: an
// ignored Ask ages into Still open and is never nagged; a dismissed family is
// quiet from its third member; a declined area never gets its channel.
type Policy struct {
	Name string
	Doc  string
	// AnswerAfter is how long the person takes to answer an Ask (moved out
	// of quiet hours; a critical Ask is answered at once by a responsive
	// person). 0 never answers.
	AnswerAfter time.Duration
	// Channel is accept, decline or ignore (left pending).
	Channel      string
	ChannelAfter time.Duration
	// DismissFamily is a kind family dismissed the first two times.
	DismissFamily string
	// Rename renames the first accepted channel a day later; Move moves a
	// thread into it a day later.
	Rename, Move bool
}

var policies = []Policy{
	{PolicyResponsive, "answers within the hour, accepts channel proposals", answerFast, channelAccept, answerFast, "", false, false},
	{PolicySlow, "answers a day later, accepts channel proposals a day later", answerSlow, channelAccept, answerSlow, "", false, false},
	{PolicyIgnore, "never answers an Ask, leaves channel proposals pending", 0, channelIgnore, 0, "", false, false},
	{PolicyDismiss, "responsive; dismisses the newsletter digest twice (learning)", answerFast, channelAccept, answerFast, FamilyDigest, false, false},
	{PolicyRename, "responsive; renames the first channel it accepts", answerFast, channelAccept, answerFast, "", true, false},
	{PolicyMove, "responsive; moves a thread into the first channel it accepts", answerFast, channelAccept, answerFast, "", false, true},
	{PolicyDecline, "responsive; says no to every channel proposal", answerFast, channelDecline, answerFast, "", false, false},
}

// Policies lists the simulated people.
func Policies() []Policy { return append([]Policy(nil), policies...) }

func policyByName(name string) (Policy, error) {
	for _, p := range policies {
		if p.Name == name {
			return p, nil
		}
	}
	var names []string
	for _, p := range policies {
		names = append(names, p.Name)
	}
	return Policy{}, fmt.Errorf("sim: unknown policy %q (have %s)", name, strings.Join(names, ", "))
}
