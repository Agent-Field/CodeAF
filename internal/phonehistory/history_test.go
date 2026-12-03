package phonehistory

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEntryAndTurnAnchorsRemainStableAfterAppending(t *testing.T) {
	at := time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC)
	rows := []Entry{
		{ID: "old", Turn: "1", At: at, Text: strings.Repeat("é", 600)},
		{ID: "old-reply", Turn: "1", At: at},
		{ID: "new", Turn: "2", At: at.Add(2 * time.Hour)},
		{ID: "new-reply", Turn: "2", At: at.Add(2 * time.Hour)},
	}
	latest, err := Entries(rows, "", "", "", 2)
	if err != nil || latest.Next != "new" {
		t.Fatalf("latest: %+v, %v", latest, err)
	}
	rows = append(rows, Entry{ID: "newer", Turn: "3"})
	old, err := Entries(rows, latest.Next, "", "", 2)
	if err != nil || len(old.Entries) != 2 || old.Entries[0].ID != "old" || !old.Entries[0].Truncated {
		t.Fatalf("previous: %+v, %v", old, err)
	}
	anchored, err := Entries(rows, "", "", "2", 2)
	if err != nil || len(anchored.Entries) != 2 || anchored.Entries[0].ID != "new" {
		t.Fatalf("turn: %+v, %v", anchored, err)
	}
	tail, err := Turns(rows, "", 2)
	if err != nil || tail.Next != "2" || tail.Turns[0].Day != "2026-12-01" {
		t.Fatalf("turn index: %+v, %v", tail, err)
	}
	if _, err := Entries(rows, "missing", "", "", 2); !errors.Is(err, ErrAnchor) {
		t.Fatalf("expected missing anchor, got %v", err)
	}
}
