package store

import (
	"testing"
	"time"
)

func TestParseFollowedAtReadsTheKeptMomentOrNone(t *testing.T) {
	if got := parseFollowedAt("2026-11-12T09:30:00Z"); !got.Equal(time.Date(2026, 11, 12, 9, 30, 0, 0, time.UTC)) {
		t.Fatalf("parseFollowedAt = %v", got)
	}
	if !parseFollowedAt("").IsZero() {
		t.Fatal("an older follow without a time read as a moment")
	}
}
