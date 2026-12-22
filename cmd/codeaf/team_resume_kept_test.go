package main

// A CONVERSATION THE APP KEEPS OFF THIS COMPUTER IS NEVER OPENED HEADLESS BY A
// CREW'S WAKE (review of 2026-12-21): the team-resume door's hello carries no
// launch, so the host would open it with the whole belt. The door refuses one
// the app's state file marks, and one whose marks cannot be read, and dials
// nothing; an unmarked conversation is dialled as before.

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestTheTeamResumeDoorNeverOpensAKeptConversationHeadless(t *testing.T) {
	t.Setenv(home.EnvVar, t.TempDir())
	if err := os.MkdirAll(filepath.Dir(appStatePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	transcript := func(id string) string {
		path := filepath.Join(t.TempDir(), id, "session.jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	dialled := errors.New("dialled")
	door := func(file string) (int, error) {
		calls := 0
		err := resumeTeamConversation(file, t.TempDir(), func(string) (net.Conn, error) {
			calls++
			return nil, dialled
		})
		return calls, err
	}
	write := func(raw string) {
		if err := os.WriteFile(appStatePath(), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"off_computer":{"home-afi":true},"app_tools_only":{"task-afi":true},"private_task_chats":{"private-afi":true}}`)
	for _, id := range []string{"home-afi", "task-afi", "private-afi"} {
		if calls, err := door(transcript(id)); calls != 0 || !errors.Is(err, errKeptHeadless) {
			t.Errorf("%s: the door dialled %d time(s), %v", id, calls, err)
		}
	}
	if calls, err := door(transcript("plain")); calls != 1 || !errors.Is(err, dialled) {
		t.Errorf("an unmarked conversation: %d dial(s), %v", calls, err)
	}
	write(`{"off_computer":`)
	if calls, err := door(transcript("plain")); calls != 0 || err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Errorf("an unreadable state file: %d dial(s), %v", calls, err)
	}
}

// THE DOOR ALSO REFUSES A PRIVATE TASK CHAT KNOWN ONLY BY ITS TITLE, AND A
// CONVERSATION OUTSIDE THIS HOME WHEN THIS HOME KEEPS NO STATE FILE (review
// round 4): neither has a mark here to read, and either may be kept.
func TestTheTeamResumeDoorRefusesATitledPrivateChatAndAnotherHomesConversation(t *testing.T) {
	root := t.TempDir()
	t.Setenv(home.EnvVar, root)
	dialled := errors.New("dialled")
	door := func(file string) (int, error) {
		calls := 0
		err := resumeTeamConversation(file, t.TempDir(), func(string) (net.Conn, error) {
			calls++
			return nil, dialled
		})
		return calls, err
	}
	transcript := func(under, id, title string) string {
		path := filepath.Join(under, id, "transcript.jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if title != "" {
			if err := session.SaveMeta(filepath.Dir(path), session.Meta{ID: id, Title: title, LiteralName: true}); err != nil {
				t.Fatal(err)
			}
		}
		return path
	}
	// No state file anywhere in this home.
	if calls, err := door(transcript(root, "private-afi", privateTaskAfiTitle)); calls != 0 || !errors.Is(err, errKeptHeadless) {
		t.Errorf("a private task chat known by its title: %d dial(s), %v", calls, err)
	}
	if calls, err := door(transcript(t.TempDir(), "elsewhere", "")); calls != 0 || err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Errorf("a conversation outside this home with no state file here: %d dial(s), %v", calls, err)
	}
	if calls, err := door(transcript(root, "plain", "Fix the header")); calls != 1 || !errors.Is(err, dialled) {
		t.Errorf("an unmarked conversation in this home: %d dial(s), %v", calls, err)
	}
}
