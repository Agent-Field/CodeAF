package session

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/roles"
)

// OWNER NOTE N3: a person never thinks about tokens. An errand gets the
// model's own output room, a long answer is continued and stitched, a broken
// JSON answer is repaired once, and only a stall ends a call.

func cutResponse(text string) *ai.Response {
	response := textResponse(text)
	response.Choices[0].FinishReason = "length"
	return response
}

func lastText(msgs []ai.Message) string { return messageContentText(msgs[len(msgs)-1]) }

// THE CALLER'S BOUND IS NOT THE ANSWER'S: no ceiling goes on the wire, so the
// model answers with its own room. Money is the only guard.
func TestAnErrandSendsNoOutputBoundWhateverTheCallerAsked(t *testing.T) {
	c := &replyCompleter{answer: func(_ context.Context, _ []ai.Message, req ai.Request) (*ai.Response, error) {
		if req.MaxTokens != nil {
			t.Errorf("an errand sent an output bound: %d", *req.MaxTokens)
		}
		return textResponse(`{"ok":true}`), nil
	}}
	a, _ := newTestAgent(t, pricedAt(c, 0.02), func(cfg *Config) { cfg.OneModel = true })
	ask := errandAsk("role_draft")
	ask.MaxTokens = 1024
	got, err := a.RunErrand(t.Context(), ask)
	if err != nil || got.Text != `{"ok":true}` || got.Reason != "" {
		t.Fatalf("answer=%+v err=%v", got, err)
	}
}

// A LENGTH-CUT ANSWER IS CONTINUED, NOT LOST: the runner asks the same model
// to go on from where it stopped and stitches the pieces, each paid for.
func TestALengthCutAnswerIsContinuedAndStitched(t *testing.T) {
	pieces := []*ai.Response{cutResponse(`{"name":"Release `), cutResponse(`captain","instructions":"Ship `), textResponse(`on Fridays."}`)}
	c := &replyCompleter{}
	c.answer = func(_ context.Context, msgs []ai.Message, req ai.Request) (*ai.Response, error) {
		n := int(c.calls.Load())
		if n > 1 {
			if req.ResponseFormat != nil {
				t.Errorf("continuation %d asked for a whole JSON object", n)
			}
			if msgs[len(msgs)-2].Role != "assistant" || !strings.Contains(lastText(msgs), "Continue") {
				t.Errorf("continuation %d did not carry the answer so far: %+v", n, msgs)
			}
		}
		return pieces[n-1], nil
	}
	a, _ := newTestAgent(t, pricedAt(c, 0.02), func(cfg *Config) { cfg.OneModel = true })
	got, err := a.RunErrand(t.Context(), errandAsk("role_draft"))
	want := `{"name":"Release captain","instructions":"Ship on Fridays."}`
	if err != nil || got.Reason != "" || got.Text != want {
		t.Fatalf("answer=%+v err=%v, want %s", got, err, want)
	}
	if c.calls.Load() != 3 || got.Usage.Out != 15 {
		t.Fatalf("calls=%d usage=%+v, want 3 calls and every piece's cost", c.calls.Load(), got.Usage)
	}
}

// A plain answer is continued too, at most three times; what the model wrote
// by then is the answer, never nothing.
func TestAPlainAnswerIsContinuedAtMostThreeTimes(t *testing.T) {
	c := &replyCompleter{answer: func(context.Context, []ai.Message, ai.Request) (*ai.Response, error) {
		return cutResponse("more "), nil
	}}
	a, _ := newTestAgent(t, pricedAt(c, 0.02), func(cfg *Config) { cfg.OneModel = true })
	ask := errandAsk("notes")
	ask.JSON = false
	got, err := a.RunErrand(t.Context(), ask)
	if err != nil || got.Reason != "" || got.Text != "more more more more" || c.calls.Load() != 4 {
		t.Fatalf("answer=%+v err=%v calls=%d", got, err, c.calls.Load())
	}
}

// A JSON ANSWER THAT DOES NOT PARSE GETS ONE SCHEMA-GUIDED REPAIR, never a
// failure the person has to understand.
func TestABrokenJSONAnswerIsRepairedOnce(t *testing.T) {
	c := &replyCompleter{}
	c.answer = func(_ context.Context, msgs []ai.Message, req ai.Request) (*ai.Response, error) {
		if c.calls.Load() == 1 {
			return textResponse(`{"name":"Release captain", "instructions": "Ship`), nil
		}
		if !strings.Contains(messageContentText(msgs[0]), `"required"`) || !strings.Contains(lastText(msgs), "Release captain") {
			t.Errorf("the repair did not carry the schema and the broken answer: %+v", msgs)
		}
		if req.ResponseFormat == nil {
			t.Error("the repair did not ask for JSON")
		}
		return textResponse(`{"name":"Release captain","instructions":"Ship."}`), nil
	}
	a, _ := newTestAgent(t, pricedAt(c, 0.02), func(cfg *Config) { cfg.OneModel = true })
	ask := errandAsk("role_draft")
	ask.JSONSchema = []byte(`{"type":"object","required":["name","instructions"]}`)
	got, err := a.RunErrand(t.Context(), ask)
	if err != nil || got.Reason != "" || got.Text != `{"name":"Release captain","instructions":"Ship."}` || c.calls.Load() != 2 {
		t.Fatalf("answer=%+v err=%v calls=%d", got, err, c.calls.Load())
	}
	c.calls.Store(0)
	c.answer = func(context.Context, []ai.Message, ai.Request) (*ai.Response, error) {
		return textResponse(`{"broken"`), nil
	}
	ask.Purpose = "role_draft_two"
	if got, _ := a.RunErrand(t.Context(), ask); got.Reason != ErrandInvalidJSON || c.calls.Load() != 2 {
		t.Fatalf("a second broken answer was not invalid_json after one repair: %+v calls=%d", got, c.calls.Load())
	}
}

// THE WAIT FOLLOWS PROGRESS: a call that stalls is asked once more, and a
// second stall is an honest deadline.
func TestAStalledErrandIsRetriedOnceThenSaysDeadline(t *testing.T) {
	defer func(was time.Duration) { errandStall = was }(errandStall)
	errandStall = 40 * time.Millisecond
	c := &replyCompleter{}
	c.answer = func(ctx context.Context, _ []ai.Message, _ ai.Request) (*ai.Response, error) {
		if c.calls.Load() == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return textResponse(`{"ok":true}`), nil
	}
	a, _ := newTestAgent(t, pricedAt(c, 0.02), func(cfg *Config) { cfg.OneModel = true })
	got, err := a.RunErrand(t.Context(), errandAsk("stall_once"))
	if err != nil || got.Text != `{"ok":true}` || c.calls.Load() != 2 {
		t.Fatalf("a stall was not retried: %+v err=%v calls=%d", got, err, c.calls.Load())
	}
	c.calls.Store(0)
	c.answer = func(ctx context.Context, _ []ai.Message, _ ai.Request) (*ai.Response, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	got, err = a.RunErrand(t.Context(), errandAsk("stall_twice"))
	if err != nil || got.Reason != ErrandDeadline || c.calls.Load() != 2 {
		t.Fatalf("two stalls: %+v err=%v calls=%d", got, err, c.calls.Load())
	}
}

func TestAStreamingErrandKeepsItsNodeTrailAndDoesNotStall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !answersChatOnly(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flush := w.(http.Flusher)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for range 8 {
			_, _ = io.WriteString(w, "data: "+`{"choices":[{"index":0,"delta":{"reasoning":"thinking "}}]}`+"\n\n")
			flush.Flush()
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
			}
		}
		_, _ = io.WriteString(w, "data: "+`{"choices":[{"index":0,"delta":{"content":"{\"ok\":true}"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	client, err := provider.NewClient(provider.Config{
		APIKey: "test-key", BaseURL: server.URL, Model: "test/model", HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	nest := newDivideNestOn(t, wideBrief, 0, client, nil)
	trail := nest.node.trailCalls(nest.parent, TaskPhaseNotice{Phase: TaskPhaseSizing}, roles.RoleTitle)
	defer func(was time.Duration) { errandStall = was }(errandStall)
	errandStall = 500 * time.Millisecond

	got, err := nest.node.RunErrand(trail.watching(t.Context()), errandAsk("stream_progress"))
	trail.end()
	if err != nil || got.Reason != "" || got.Text != `{"ok":true}` {
		t.Fatalf("streaming errand: %+v err=%v", got, err)
	}
	flights := flightsIn(t, nest.journal)
	if len(flights) != 2 || flights[0].Phase != string(provider.CallStarted) ||
		flights[1].End != string(provider.CallEndAnswered) || flights[1].Reasoning == 0 {
		t.Fatalf("node trail = %+v, want one request with its reasoning and answer", flights)
	}
}
