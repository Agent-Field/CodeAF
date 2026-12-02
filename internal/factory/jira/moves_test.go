package jira_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/inbox"
	"github.com/Agent-Field/codeaf/internal/factory/jira"
	"github.com/Agent-Field/codeaf/internal/factory/jira/jirastub"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// MOVING A TICKET IS ITS OWN SETTING, OFF UNTIL A PERSON NAMES A STATUS for a
// moment: the factory then moves the ticket a job came from to that status,
// and only through a transition Jira offers this credential on that ticket. A
// status Jira does not offer moves nothing, and a moment with no status
// moves nothing.
func TestAJiraTicketMovesToTheStatusSetForAnOutcome(t *testing.T) {
	s := stub(t)
	ctx := context.Background()
	floor, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &jira.Connection{Store: floor, Profile: t.TempDir()}
	if _, err := c.SetMoves(jira.Moves{Merged: "Done"}); err == nil {
		t.Fatal("moves were set with no connection")
	}
	st, err := c.Connect(ctx, s.URL, stubEmail, stubToken, "project = FL")
	if err != nil || st.Moves != (jira.Moves{}) {
		t.Fatalf("a new connection moves tickets: %+v %v", st.Moves, err)
	}
	s.SetTransitions("In Review", "Done")
	key := s.CreateIssue(jirastub.Issue{Project: "FL", Summary: "x"})
	if err := c.Replier().Reply(ctx, key, inbox.Event{Kind: inbox.EventMerged, URL: "https://x.test/pr/1"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Moves(); len(got) != 0 {
		t.Fatalf("moved with the setting off: %v", got)
	}
	if st, err = c.SetMoves(jira.Moves{PROpened: "In Review", Merged: "Done", NeedsPerson: "Blocked"}); err != nil || st.Moves.Merged != "Done" {
		t.Fatalf("set: %+v %v", st.Moves, err)
	}
	for _, ev := range []inbox.Event{
		{Kind: inbox.EventPROpened, URL: "https://x.test/pr/1"},
		{Kind: inbox.EventStuck, Text: "Needs a person."},
		{Kind: inbox.EventMerged, URL: "https://x.test/pr/1"},
	} {
		if err := c.Replier().Reply(ctx, key, ev); err != nil {
			t.Fatal(err)
		}
	}
	if got := fmt.Sprint(s.Moves()); got != fmt.Sprintf("[%s>In Review %s>Done]", key, key) {
		t.Fatalf("moves = %s", got)
	}
}
