package factory

import (
	"slices"
	"strings"
	"time"
)

// A TEAM'S REVIEW OF ITS REQUESTS (FL6a). A team whose intake reviews holds
// every request sent to it on one Ask to its reviewer (the team's lead, else
// its receiver): Take it puts the task back where it was, Turn it down makes
// it won't do. Nothing about who may request into the workstream changes; the
// hold only adds a person's yes before the team's work starts.

// TeamReviewAskID prefixes the Ask a held team request waits on.
const TeamReviewAskID = "ask_team_review_"

// The answers a team review offers.
const (
	TeamReviewTake    = "take"
	TeamReviewDecline = "decline"
)

// IsTeamReviewAsk is whether ask is a team review's hold.
func IsTeamReviewAsk(ask TaskAsk) bool { return strings.HasPrefix(ask.ID, TeamReviewAskID) }

// HoldTeamRequest puts the team review Ask on t, decided by reviewer.
func HoldTeamRequest(t WorkstreamTask, team string, reviewer PersonRef, newID func() string, now time.Time) (WorkstreamTask, WorkstreamTaskEvent) {
	stamp := now.UTC().Format(time.RFC3339Nano)
	team = firstNonEmpty(team, "The team")
	ask := TaskAsk{
		ID:     TeamReviewAskID + newID(),
		Title:  "Take this request?",
		Detail: team + " reviews the requests it is sent before its work starts on them.",
		Options: []TaskAskOption{
			{ID: TeamReviewTake, Label: "Take it", Recommended: true},
			{ID: TeamReviewDecline, Label: "Turn it down"},
		},
		AskedAt: stamp, Decider: &reviewer,
		By:   &TaskEventBy{Kind: TaskByAfi, Name: "Afi"},
		Then: t.State,
	}
	t.Asks = append(slices.Clone(t.Asks), ask)
	t.State = TaskNeeds
	t.Rev, t.UpdatedAt = t.Rev+1, stamp
	return t, WorkstreamTaskEvent{ID: newID(), Task: t.ID, At: stamp, By: *ask.By, Kind: TaskEventState,
		Text: "Held for " + firstNonEmpty(reviewer.Name, reviewer.ID) + " to review"}
}

// answerTeamReview applies a team review's answer once nothing else is asked.
func answerTeamReview(t WorkstreamTask, option string) WorkstreamTask {
	if option == TeamReviewDecline && t.Ask == nil && len(t.Asks) == 0 {
		t.State = TaskWontDo
	}
	return t
}
