package knowledge_test

import (
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/knowledgefixture"
)

// L05: the Review detail lists what one chat taught across every page, not
// only the page being reviewed.
func TestSessionLessonsSpanEveryPageThatChatTaught(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	fixture := `{"relations":[],"sources":{"a":{"id":"a","session":"chat-a","role":"user","text":"Use 7443","ts":"2026-10-25T12:00:00Z"},"b":{"id":"b","session":"chat-b","role":"user","text":"Retry twice","ts":"2026-10-26T12:00:00Z"},"a2":{"id":"a2","session":"chat-a","role":"user","text":"Back off 5s","ts":"2026-10-25T12:01:00Z"}},"claims":[{"id":"port","text":"Use 7443","kind":"fact","status":"active","evidence":[{"source":"a","quote":"Use 7443"}]},{"id":"retry","text":"Retry twice","kind":"fact","status":"active","evidence":[{"source":"b","quote":"Retry twice"}]},{"id":"backoff","text":"Back off 5s","kind":"fact","status":"active","evidence":[{"source":"a2","quote":"Back off 5s"}]}],"notes":[{"id":"relay","title":"Relay","kind":"subject","claims":["port","retry"],"sections":[]},{"id":"webhooks","title":"Webhooks","kind":"subject","claims":[],"sections":[{"heading":"Retry","paragraphs":[{"text":"Back off 5s","claims":["backoff"]}]}]}]}`
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := v.SessionLessons("chat-a")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"relay/port": "Use 7443", "webhooks/backoff": "Back off 5s"}
	if len(got) != len(want) {
		t.Fatalf("lessons = %+v", got)
	}
	for _, l := range got {
		if want[l.Page+"/"+l.Claim] != l.Text || l.Title == "" {
			t.Fatalf("unexpected lesson %+v", l)
		}
	}
	none, err := v.SessionLessons("chat-z")
	if err != nil || len(none) != 0 {
		t.Fatalf("unknown chat taught %+v (%v)", none, err)
	}
}
