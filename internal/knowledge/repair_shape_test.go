package knowledge_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

// The call after a malformed answer says what the role's own answer looks
// like. Extraction answers with claims, never with the sections a page writer
// answers with, so its second ask names claims.
func TestKnowledgeRetryAfterAMalformedAnswerNamesTheRolesOwnShape(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	if err := v.Capture(knowledge.Source{ID: "s", Session: "chat", Role: "user", TS: "2026-10-25T12:00:00Z", Text: "Cedar queues jobs."}); err != nil {
		t.Fatal(err)
	}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	var systems []string
	http.DefaultTransport = knowledgeTransport(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Model    string
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		result := `{"subjects":[]}`
		if strings.Contains(body.Messages[1].Content, `"messages"`) {
			systems = append(systems, body.Messages[0].Content)
			result = `{"claims":"not an array"}`
			if len(systems) > 1 {
				result = `{"claims":[],"notes":[],"relations":[],"aliases":[]}`
			}
		}
		reply, _ := json.Marshal(map[string]any{"model": body.Model, "usage": map[string]any{"prompt_tokens": 2, "completion_tokens": 2, "total_tokens": 4, "cost": 0.001}, "choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": result}}}})
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(reply))}, nil
	})
	if err := v.Flush(t.Context(), "fixture", true); err == nil {
		t.Fatal("a malformed extraction was accepted")
	}
	time.Sleep(2100 * time.Millisecond)
	if err := v.Flush(t.Context(), "fixture", true); err != nil {
		t.Fatalf("the second ask failed: %v", err)
	}
	if len(systems) != 2 {
		t.Fatalf("extraction asked %d times, want 2", len(systems))
	}
	retry := strings.TrimPrefix(systems[1], systems[0])
	if retry == "" || !strings.Contains(retry, `"claims"`) || strings.Contains(retry, "sections") {
		t.Fatalf("the second ask does not name the extraction's own shape:\n%s", retry)
	}
}
