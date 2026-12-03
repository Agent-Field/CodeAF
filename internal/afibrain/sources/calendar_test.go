package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
)

type fakeCalendar struct {
	mu       sync.Mutex
	requests []string
}

func (f *fakeCalendar) server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r.URL.RawQuery)
		f.mu.Unlock()
		if r.URL.Path != "/calendars/primary/events" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("singleEvents") == "true" {
			t.Error("sync expands recurring events; an endless series never finishes a full sync")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case q.Get("syncToken") == "stale":
			w.WriteHeader(http.StatusGone)
			fmt.Fprint(w, `{"error":{"code":410,"message":"Sync token is no longer valid, a full sync is required."}}`)
		case q.Get("syncToken") == "s2":
			if q.Get("timeMin") != "" {
				t.Error("timeMin sent with a sync token")
			}
			fmt.Fprint(w, `{"items":[{"id":"e1","etag":"\"2\"","status":"cancelled","updated":"2026-12-01T12:00:00Z"}],"nextSyncToken":"s3"}`)
		case q.Get("syncToken") != "":
			t.Errorf("unexpected sync token %q", q.Get("syncToken"))
		case q.Get("pageToken") == "":
			if q.Get("timeMin") != "2026-11-30T09:00:00Z" {
				t.Errorf("full sync timeMin %q", q.Get("timeMin"))
			}
			fmt.Fprint(w, `{"items":[{"id":"e1","etag":"\"1\"","status":"confirmed","summary":"Planning sync","description":"Agenda: Q1 plan",
			  "location":"Room 4","updated":"2026-12-01T08:00:00Z","start":{"dateTime":"2026-12-02T15:00:00Z"},"end":{"dateTime":"2026-12-02T15:30:00Z"},
			  "organizer":{"email":"me@example.test"},"attendees":[{"email":"me@example.test"},{"email":"dana@client.example"}]}],"nextPageToken":"pg2"}`)
		default:
			fmt.Fprint(w, `{"items":[{"id":"e2","etag":"\"7\"","summary":"Offsite","updated":"2026-12-01T08:30:00Z","start":{"date":"2026-12-10"},"end":{"date":"2026-12-11"},
			  "organizer":{"email":"boss@example.test"}}],"nextSyncToken":"s2"}`)
		}
	}))
}

func TestCalendarFullSyncThenIncremental(t *testing.T) {
	f := &fakeCalendar{}
	srv := f.server(t)
	defer srv.Close()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	c := &CalendarSource{Client: srv.Client(), BaseURL: srv.URL, Now: func() time.Time { return now }}
	if c.Name() != ab.SourceCalendar {
		t.Fatalf("name %q", c.Name())
	}
	sigs, next, err := c.Poll(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if next != "s2" || len(sigs) != 2 {
		t.Fatalf("full sync: next=%q %d signals", next, len(sigs))
	}
	e1 := sigs[0]
	if e1.Source != ab.SourceCalendar || e1.ExternalID != "e1" || e1.Version != `"1"` || e1.ThreadKey != "e1" ||
		e1.Subject != "Planning sync" || e1.Scope != "" || !e1.OccurredAt.Equal(time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("e1 = %+v", e1)
	}
	for _, want := range []string{"Agenda: Q1 plan", "2026-12-02T15:00:00Z", "2026-12-02T15:30:00Z", "Room 4", "dana@client.example"} {
		if !strings.Contains(e1.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, e1.Body)
		}
	}
	if e1.Headers[triage.HeaderOrganizer] != "me@example.test" || !strings.Contains(e1.Headers[triage.HeaderAttendees], "dana@client.example") {
		t.Fatalf("headers %v", e1.Headers)
	}
	if !strings.Contains(sigs[1].Body, "2026-12-10") {
		t.Fatalf("all-day event body %q", sigs[1].Body)
	}
	sigs, next, err = c.Poll(context.Background(), next)
	if err != nil || next != "s3" || len(sigs) != 1 || sigs[0].Version != `"2"` || !strings.Contains(sigs[0].Body, "cancelled") {
		t.Fatalf("incremental: next=%q %+v err=%v", next, sigs, err)
	}
}

func TestCalendarGoneSyncTokenResyncs(t *testing.T) {
	f := &fakeCalendar{}
	srv := f.server(t)
	defer srv.Close()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	c := &CalendarSource{Client: srv.Client(), BaseURL: srv.URL, Now: func() time.Time { return now }}
	sigs, next, err := c.Poll(context.Background(), "stale")
	if err != nil {
		t.Fatal(err)
	}
	if next != "s2" || len(sigs) != 2 {
		t.Fatalf("410 resync: next=%q %d signals", next, len(sigs))
	}
	if len(f.requests) != 3 || !strings.Contains(f.requests[0], "syncToken=stale") || !strings.Contains(f.requests[1], "timeMin=") {
		t.Fatalf("requests %v", f.requests)
	}
}
