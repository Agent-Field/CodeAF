package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A check run keeps the times GitHub gave it, and a run GitHub has not
// finished keeps no finish: a duration is never guessed from the clock.
func TestACheckRunKeepsTheTimesGitHubGaveIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/commits/s/status":
			w.Write([]byte(`{"state":"success","statuses":[]}`))
		case "/repos/o/r/commits/s/check-runs":
			w.Write([]byte(`{"total_count":2,"check_runs":[` +
				`{"name":"build","status":"completed","conclusion":"success","html_url":"u1","started_at":"2026-12-01T10:00:00Z","completed_at":"2026-12-01T10:01:12Z"},` +
				`{"name":"e2e","status":"in_progress","html_url":"u2","started_at":"2026-12-01T10:00:05Z","completed_at":null}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	_, runs, err := testClient(srv.URL, "tok").CheckRuns(context.Background(), "o", "r", "s")
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs %+v %v", runs, err)
	}
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if !runs[0].StartedAt.Equal(start) || runs[0].CompletedAt.Sub(runs[0].StartedAt) != 72*time.Second {
		t.Fatalf("a finished run's times are %v..%v", runs[0].StartedAt, runs[0].CompletedAt)
	}
	if runs[1].StartedAt.IsZero() || !runs[1].CompletedAt.IsZero() {
		t.Fatalf("an unfinished run's times are %v..%v, want a start and no finish", runs[1].StartedAt, runs[1].CompletedAt)
	}
}
