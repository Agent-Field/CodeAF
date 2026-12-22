package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/teams"
)

// The owner may finish the erase and retire before the app sees the reply.
type lostDeleteReply struct {
	*fakeConversation
	erase func() error
}

func (c *lostDeleteReply) DeleteOwnConversation() error { return c.erase() }

func TestDeleteAgentLostOwnerReply(t *testing.T) {
	for _, tc := range []struct {
		name              string
		cell, failedFirst bool
	}{
		{name: "saved transcript"},
		{name: "cell transcript", cell: true},
		{name: "closed before erase", cell: true, failedFirst: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, bucket := collectionKeepEnvironment(t)
			t.Cleanup(teams.Close)
			const id = "0123456789abcdef"
			if tc.cell {
				if err := os.MkdirAll(filepath.Join(bucket, id, cell.StateDir), 0700); err != nil {
					t.Fatal(err)
				}
			}
			dir := writeV3Session(t, bucket, id, "disposable notes", time.Now())
			if err := session.SaveMeta(dir, session.Meta{ID: id, Workspace: root, Model: "test/model"}); err != nil {
				t.Fatal(err)
			}
			file := session.Place{Dir: dir}.Transcript()
			original, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}

			// A team can retain its pre-migration reference to a cell.
			team := teams.Team{Members: []teams.Member{{Key: file, File: filepath.Join(dir, filepath.Base(file))}}}
			present := func(want bool) {
				t.Helper()
				if here, err := appConversationHere(team, file); err != nil || here != want {
					t.Fatalf("team member presence = %v, %v, want %v", here, err, want)
				}
				if here := appCloseConversationExists(dir); here != want {
					t.Fatalf("restart presence = %v, want %v", here, want)
				}
				if here := competencePlaces()(root); here != want {
					t.Fatalf("competence presence = %v, want %v", here, want)
				}
			}
			present(true)

			closed := errors.New("this connection is closed")
			opens, attempts, releases := 0, 0, 0
			b := newFakeBackend(newAppRecorder(), func(ask appOpenAsk) (*appConn, error) {
				opens++
				owner := &lostDeleteReply{fakeConversation: &fakeConversation{}, erase: func() error {
					attempts++
					if !tc.failedFirst || attempts > 1 {
						if err := session.DeleteConversationUnder(session.PlacesRoot(), config.ProfileDir(), file, nil, nil); err != nil {
							t.Fatal(err)
						}
					}
					return closed
				}}
				return &appConn{Conv: owner, Workspace: root, Transcript: ask.Transcript, Release: func() { releases++ }}, nil
			})
			defer b.Close()

			want := 1
			if tc.failedFirst {
				if err := b.DeleteAgent(id); !errors.Is(err, closed) {
					t.Fatalf("incomplete deletion lost the owner error: %v", err)
				}
				if got, err := os.ReadFile(file); err != nil || string(got) != string(original) {
					t.Fatalf("failed delete changed the transcript: %v", err)
				}
				if opens != 1 || attempts != 1 || releases != 1 {
					t.Fatalf("expected the broken owner to be released once: opens=%d attempts=%d releases=%d", opens, attempts, releases)
				}
				present(true)
				want++
			}
			if err := b.DeleteAgent(id); err != nil {
				t.Fatalf("confirmed deletion returned a transport error: %v", err)
			}
			if !session.ConversationDeletionComplete(file, id) {
				t.Fatal("the owner left an incomplete deletion")
			}
			present(false)
			var registered bool
			b.locked(func() { registered = b.agents[id] != nil })
			if registered {
				t.Fatal("deleted conversation is still registered")
			}
			// A second window can still hold the saved id. The lifetime
			// marker must settle its request without reopening the journal.
			if err := b.DeleteAgent(id); err != nil {
				t.Fatalf("retry of a completed deletion: %v", err)
			}
			if opens != want || attempts != want || releases != want {
				t.Fatalf("wanted %d owner calls, got opens=%d attempts=%d releases=%d", want, opens, attempts, releases)
			}
		})
	}
}

func TestConversationPresenceRefusesUnknownLayout(t *testing.T) {
	if _, err := appConversationMarkedDeleted(""); err == nil {
		t.Fatal("an empty session directory must never resolve against the current directory")
	}
	dir := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, cell.StateDir)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if appCloseConversationExists(dir) {
		t.Fatal("restart followed an unrelated state directory")
	}
	file := session.Place{Dir: dir}.Transcript()
	team := teams.Team{Members: []teams.Member{{Key: file, File: file}}}
	if here, err := appConversationHere(team, file); here || err == nil {
		t.Fatalf("unknown manager presence must not authorize replacement: here=%v err=%v", here, err)
	}
}
