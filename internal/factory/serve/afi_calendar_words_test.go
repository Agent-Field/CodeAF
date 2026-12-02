package serve

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// The Today aside names each meeting: the calendar snapshot carries the
// event's title, place, guests and rooms exactly as the viewer's own calendar
// gives them, and keeps none of them on disk.
func TestAfiCalendarSnapshotNamesEventsWithoutKeepingThem(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	o.h.config.AfiSources = AfiSourceConfig{
		Key: strings.Repeat("cd", 32), GoogleID: "example", GoogleSecret: "fixture-app",
		HTTPClient: &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "www.googleapis.com" || r.Header.Get("Authorization") != "Bearer fixture-private" {
				t.Fatal("unexpected calendar request")
			}
			if fields := r.URL.Query().Get("fields"); !strings.Contains(fields, "summary") || !strings.Contains(fields, "attendees(") {
				t.Fatalf("calendar read did not ask for the event's words: %q", fields)
			}
			start := o.now.UTC().Format(time.RFC3339)
			end := o.now.Add(45 * time.Minute).UTC().Format(time.RFC3339)
			text := fmt.Sprintf(`{"timeZone":"UTC","items":[
				{"id":"review","summary":" Design review ","location":"Room 4","start":{"dateTime":%q},"end":{"dateTime":%q},
				 "attendees":[{"displayName":"Ivan","email":"ivan@example.com","responseStatus":"accepted"},
				              {"email":"farah@example.com","responseStatus":"tentative"},
				              {"email":"me@example.com","self":true,"responseStatus":"accepted"},
				              {"displayName":"Room 4","email":"room4@resource.example.com","resource":true},
				              {"responseStatus":"accepted"}]},
				{"id":"busy","start":{"dateTime":%q},"end":{"dateTime":%q}}]}`, start, end, start, end)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text))}, nil
		})},
	}
	cfg, _ := o.h.afiOAuthConfig("calendar")
	conn, err := o.h.saveAfiGrant("santosh", "calendar", "", 0, &store.AfiSourceToken{Access: "fixture-private"}, cfg.Scopes)
	if err != nil {
		t.Fatal(err)
	}
	settings := factory.AfiSourceSettings{Space: "org", Source: "calendar", ConnectionID: conn.ID, Watch: true, Timezone: "UTC"}
	o.do(t, "santosh", "PUT", "/v1/afi/sources/configure", 0, settings, 200, nil)
	var snapshot struct {
		Sources []factory.AfiSource `json:"sources"`
	}
	o.do(t, "santosh", "GET", "/v1/afi/sources/snapshot?space=org", -1, nil, 200, &snapshot)
	events := snapshot.Sources[3].Calendar
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	review, busy := events[0], events[1]
	if review.Summary != "Design review" || review.Location != "Room 4" {
		t.Fatalf("review words = %q at %q", review.Summary, review.Location)
	}
	want := []factory.AfiEventAttendee{
		{Name: "Ivan", Response: "accepted"},
		{Name: "farah@example.com", Response: "tentative"},
		{Name: "me@example.com", Self: true, Response: "accepted"},
	}
	if fmt.Sprint(review.Attendees) != fmt.Sprint(want) || len(review.Rooms) != 1 || review.Rooms[0] != "Room 4" {
		t.Fatalf("guests = %+v rooms = %+v", review.Attendees, review.Rooms)
	}
	if busy.Summary != "" || busy.Location != "" || busy.Attendees != nil || busy.Rooms != nil {
		t.Fatalf("an event with no words gained some: %+v", busy)
	}
	disk, err := os.ReadFile(filepath.Join(o.st.Root(), "afi.json"))
	if err != nil || strings.Contains(string(disk), "Design review") || strings.Contains(string(disk), "ivan@example.com") {
		t.Fatal("calendar words were kept on disk")
	}
}
