package jira_test

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/inbox"
	"github.com/Agent-Field/codeaf/internal/factory/jira"
	"github.com/Agent-Field/codeaf/internal/factory/jira/jirastub"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// Each moment the factory writes back on a ticket is its own setting: the
// pull request link, the merge, and the job's words when it stops for a
// person. All are on until a person turns one off; a moment turned off
// comments nothing on the ticket, the others still do, and connecting again
// keeps the choice. Nothing can be set while the factory is not connected.
func TestEachJiraWriteBackMomentIsItsOwnSetting(t *testing.T) {
	s := stub(t)
	ctx := context.Background()
	floor, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &jira.Connection{Store: floor, Profile: t.TempDir()}
	if _, err := c.SetReplies(jira.Replies{}); err == nil {
		t.Fatal("replies were set with no connection")
	}
	st, err := c.Connect(ctx, s.URL, stubEmail, stubToken, "project = FL")
	if err != nil {
		t.Fatal(err)
	}
	if st.Replies != jira.AllReplies {
		t.Fatalf("a new connection's replies: %+v", st.Replies)
	}
	st, err = c.SetReplies(jira.Replies{PROpened: true, Merged: false, NeedsPerson: true})
	if err != nil || st.Replies.Merged || !st.Replies.PROpened || !st.Replies.NeedsPerson {
		t.Fatalf("set: %+v %v", st.Replies, err)
	}

	key := s.CreateIssue(jirastub.Issue{Project: "FL", Summary: "x"})
	for _, ev := range []inbox.Event{
		{Kind: inbox.EventPROpened, URL: "https://x.test/pr/1"},
		{Kind: inbox.EventMerged, URL: "https://x.test/pr/1"},
		{Kind: inbox.EventStuck, Text: "Needs a person: the tests fail."},
	} {
		if err := c.Replier().Reply(ctx, key, ev); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Comments(key); len(got) != 2 {
		t.Fatalf("comments with merge off: %v", got)
	}

	if st, err = c.Connect(ctx, s.URL, stubEmail, stubToken, "project = FL AND labels = codeaf"); err != nil || st.Replies.Merged {
		t.Fatalf("reconnect forgot the choice: %+v %v", st.Replies, err)
	}
}
