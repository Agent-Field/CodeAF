package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestActivityHistoryIsPersonalAndReadStatusPersists(t *testing.T) {
	org := newWSOrg(t)
	notes := []factory.ActivityNotice{{
		ID: "task/example/question", At: org.now.UnixMilli(), Title: "Review the result", Source: "Example",
		Target: factory.ActivityTarget{Kind: "task", WS: "gone", Object: "example"},
	}}
	if err := org.st.ActivityUpdate("abir", factory.ActivityUpdate{Notices: notes}); err != nil {
		t.Fatal(err)
	}
	var feed factory.ActivityFeed
	org.do(t, "abir", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	if len(feed.Notices) != 1 || feed.Notices[0].Read || feed.Notices[0].Title != "Source unavailable" {
		t.Fatalf("initial notification: %+v", feed)
	}
	org.do(t, "mia", http.MethodPost, "/v1/profile/activity", -1, factory.ActivityUpdate{Read: notes[0].ID}, 204, nil)
	org.do(t, "abir", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	if feed.Notices[0].Read {
		t.Fatal("another person's acknowledgement changed my feed")
	}
	org.do(t, "abir", http.MethodPost, "/v1/profile/activity", -1, factory.ActivityUpdate{Read: notes[0].ID}, 204, nil)
	org.do(t, "abir", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	if len(feed.Notices) != 1 || !feed.Notices[0].Read {
		t.Fatalf("acknowledging should preserve the read row: %+v", feed)
	}
	org.do(t, "mia", http.MethodGet, "/v1/profile/activity", -1, nil, 200, &feed)
	if len(feed.Notices) != 0 {
		t.Fatalf("another account saw the notification: %+v", feed)
	}
}
