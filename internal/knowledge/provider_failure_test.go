package knowledge_test

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestKnowledgeIncompleteResponseReportsStageAndRetainsSources(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	if err := v.Capture(knowledge.Source{ID: "s", Session: "chat", Role: "user", TS: "2026-10-25T12:00:00Z", Text: "Cedar queues jobs."}); err != nil {
		t.Fatal(err)
	}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = knowledgeTransport(func(r *http.Request) (*http.Response, error) {
		raw := `{"model":"` + knowledge.Model + `","choices":[{"finish_reason":"length","message":{"content":"{\"claims\":["}}]}`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewBufferString(raw))}, nil
	})
	err := v.Flush(context.Background(), "fixture", true)
	if err == nil || !strings.Contains(err.Error(), "update") || !strings.Contains(err.Error(), "length") {
		t.Fatalf("incomplete result lost the failing stage/reason: %v", err)
	}
	state, e := v.Snapshot()
	if e != nil || state.Pending != 1 || len(state.Pages) != 0 {
		t.Fatalf("unfinished result consumed evidence: %+v %v", state, e)
	}
}

func TestKnowledgeCorrectsMalformedSynthesisOnItsNextBuildAttempt(t *testing.T) {
	v := synthesisFixture(t, synthesisDraft)
	captureRefinementRound(t, v, "baseline", []string{"Cedar"})

	fixture := http.DefaultTransport
	http.DefaultTransport = knowledgeTransport(func(request *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(request.Body)
		if err != nil {
			return nil, err
		}
		request.Body = io.NopCloser(bytes.NewReader(raw))
		var body struct {
			Model    string
			Messages []struct{ Content string }
		}
		if json.Unmarshal(raw, &body) == nil && len(body.Messages) > 0 {
			system := body.Messages[0].Content
			if strings.Contains(system, "connected explanatory prose") && !strings.Contains(system, "previous answer did not match") {
				reply, _ := json.Marshal(map[string]any{"model": body.Model, "usage": map[string]any{"prompt_tokens": 2, "completion_tokens": 2, "total_tokens": 4, "cost": 0.001}, "choices": []any{
					map[string]any{"finish_reason": "stop", "message": map[string]string{"content": `{"sections":"not an array"}`}},
				}})
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(reply))}, nil
			}
		}
		return fixture.RoundTrip(request)
	})

	if err := v.Flush(t.Context(), "fixture", true); err == nil || !strings.Contains(err.Error(), "invalid field") {
		t.Fatalf("build must refuse the malformed answer: %v", err)
	}
	// The ordinary background pass waits longer than this before retrying.
	time.Sleep(2100 * time.Millisecond)
	if err := v.Flush(t.Context(), "fixture", true); err != nil {
		t.Fatalf("next attempt repeated the same malformed request: %v", err)
	}
	state, err := v.Snapshot()
	if err != nil || state.Pending != 0 || len(state.Pages) == 0 {
		t.Fatalf("corrected response did not publish: %+v %v", state, err)
	}
}
