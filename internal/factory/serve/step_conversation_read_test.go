package serve_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A JOB'S KEPT STEP CONVERSATION IS READ WHERE THE JOB IS, paged, under the
// job read's own rule (the same door as its thread): the newest round by
// default, an asked round, a cursor through its lines, and not_found for a
// step or round nothing was kept for.
func TestStepConversationReadsKeptRoundsInPages(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	long := factory.StepConversation{Step: "write", Round: 2, Cut: 3}
	for i := range api.StepConversationPageMost + 5 {
		long.Entries = append(long.Entries, factory.StepEntry{Role: "agent", Text: fmt.Sprintf("line %d", i)})
	}
	for _, c := range []factory.StepConversation{
		{Step: "write", Round: 1, Entries: []factory.StepEntry{{Role: "user", Text: "make the change"}}},
		long,
	} {
		if err := st.PutStepConversation(1, c); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config
	cfg.Store = st
	s := httptest.NewServer(serve.New(factory.FixtureSeam(now), cfg))
	defer s.Close()
	base := s.URL + "/v1/jobs/1/steps/" + url.PathEscape("write") + "/conversation"

	var page api.StepConversationPage
	getJSON(t, base, &page)
	if page.Job != 1 || page.Step != "write" || page.Round != 2 || len(page.Rounds) != 2 || page.Cut != 3 {
		t.Fatalf("newest round header: %+v", page)
	}
	if len(page.Entries) != api.StepConversationPageMost || page.Cursor != 0 || page.Next != api.StepConversationPageMost || page.Entries[0].Text != "line 0" {
		t.Fatalf("first page: cursor=%d next=%d n=%d", page.Cursor, page.Next, len(page.Entries))
	}
	var rest api.StepConversationPage
	getJSON(t, fmt.Sprintf("%s?round=2&cursor=%d", base, page.Next), &rest)
	if len(rest.Entries) != 5 || rest.Next != 0 || rest.Entries[0].Text != fmt.Sprintf("line %d", api.StepConversationPageMost) {
		t.Fatalf("last page: %+v", rest)
	}
	var first api.StepConversationPage
	getJSON(t, base+"?round=1", &first)
	if first.Round != 1 || len(first.Entries) != 1 || first.Entries[0].Role != "user" {
		t.Fatalf("round 1: %+v", first)
	}
	for _, path := range []string{
		s.URL + "/v1/jobs/1/steps/review/conversation",
		base + "?round=9",
		s.URL + "/v1/jobs/999/steps/write/conversation",
	} {
		r, err := http.Get(path)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s: %d, want 404", path, r.StatusCode)
		}
	}
	r, err := http.Get(base + "?cursor=-1")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("a negative cursor: %d, want 400", r.StatusCode)
	}
}
