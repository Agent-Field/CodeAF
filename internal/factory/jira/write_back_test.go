package jira

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/inbox"
)

func TestSettingsWritesBackFollowsTheSwitches(t *testing.T) {
	on := Settings{}
	if !on.WritesBack(inbox.Event{Kind: inbox.EventPROpened}) || !on.WritesBack(inbox.Event{Kind: inbox.EventMerged}) {
		t.Fatal("a connection with no switches set must comment as before")
	}
	off := Settings{NoPRComment: true, NoMergeComment: true}
	if off.WritesBack(inbox.Event{Kind: inbox.EventPROpened}) || off.WritesBack(inbox.Event{Kind: inbox.EventMerged}) {
		t.Fatal("a switched-off comment was written")
	}
	if !off.WritesBack(inbox.Event{Kind: inbox.EventQuestion}) {
		t.Fatal("a question is not a write-back switch")
	}
}
