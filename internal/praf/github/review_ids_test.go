package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A review keeps GitHub's id for it, which its inline comments name.
func TestAReviewKeepsTheIDItsCommentsName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/pulls/2/reviews" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`[{"id":81,"user":{"login":"sam"},"state":"COMMENTED","submitted_at":"2026-12-01T10:00:00Z"}]`))
	}))
	defer srv.Close()
	reviews, err := testClient(srv.URL, "tok").Reviews(context.Background(), "o", "r", 2)
	if err != nil || len(reviews) != 1 || reviews[0].ID != 81 || reviews[0].User != "sam" {
		t.Fatalf("reviews %+v %v", reviews, err)
	}
}
