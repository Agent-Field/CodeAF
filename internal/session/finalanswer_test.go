package session

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/provider"
)

// THE FINAL ANSWER, END TO END (#225).
//
// These run against the real adapter over a scripted SSE stream, so what is
// pinned is the whole path a reply takes: the wire, internal/provider's one
// decision about what is answer and what is working (answer.go), this package's
// events, and the message the transcript keeps. THE LAST TWO MUST AGREE — what
// a replay shows later has to be what streaming showed live, and the two
// disagreeing is the report's own symptom.

// eventTexts is every delta of one kind, joined.
func eventTexts(events []Event, kind EventKind) string {
	var b strings.Builder
	for _, event := range events {
		if event.Kind == kind {
			b.WriteString(event.Text)
		}
	}
	return b.String()
}

// A TURN THAT THOUGHT AND SAID NOTHING POSTS NOTHING (owner, 2026-12-04). Afi,
// given a 👍 to acknowledge, deliberated on the reasoning field about saying
// nothing and wrote no content; its deliberation used to be promoted and posted
// as its reply. Now none of the working reaches the person's answer or the
// transcript's words, the turn is not retried as an empty reply, and what is
// kept is the withdrawal token no surface draws.
func TestATurnThatThoughtAndSaidNothingPostsNothing(t *testing.T) {
	var requests atomic.Int64
	stream := eventStreamOf(
		`{"choices":[{"index":0,"delta":{"role":"assistant","reasoning":"The person reacted with a thumbs up. "}}]}`,
		`{"choices":[{"index":0,"delta":{"reasoning":"I'll respond with an empty message."},"finish_reason":"stop"}]}`,
	)
	client, err := provider.NewClient(provider.Config{
		APIKey: "k", BaseURL: "http://provider.test", Model: "test/model",
		HTTPClient: fakeHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			stream.ServeHTTP(w, r)
		})),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	agent, _ := newTestAgent(t, client, nil)

	collected := collect(t, mustSubmit(t, agent, "The person reacted 👍 to your message."))

	if got := eventTexts(collected, EventTextDelta); got != "" {
		t.Fatalf("the working reached the person as the reply: %q", got)
	}
	if got := eventTexts(collected, EventRetrying); got != "" {
		t.Fatalf("a model that chose silence was retried as an empty reply: %q", got)
	}
	if got := messageText(lastMessage(agent)); !IsNoChangeReply(got) {
		t.Fatalf("the transcript kept %q, want the undrawn withdrawal token", got)
	}
	for _, message := range messagesOf(agent) {
		if strings.Contains(messageText(message), "thumbs up") {
			t.Fatalf("the working reached the transcript as a %s message", message.Role)
		}
	}
	if n := requests.Load(); n != 1 {
		t.Fatalf("the turn asked the model %d times, want once", n)
	}
}

// AND THE WORKING FENCED INSIDE THE ANSWER IS WORKING. A gateway that does not
// split the channels sends `<think>…</think>` in `content`; neither the tag nor
// what it holds may reach the person's answer or the transcript.
func TestWorkingFencedInTheAnswerNeverReachesTheTranscript(t *testing.T) {
	client, err := provider.NewClient(provider.Config{
		APIKey: "k", BaseURL: "http://provider.test", Model: "test/model",
		HTTPClient: fakeHTTP(eventStreamOf(
			`{"choices":[{"index":0,"delta":{"role":"assistant","content":"<think>the user wants "}}]}`,
			`{"choices":[{"index":0,"delta":{"content":"a definition</think>\n\nA semaphore "}}]}`,
			`{"choices":[{"index":0,"delta":{"content":"counts."},"finish_reason":"stop"}]}`,
		)),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	agent, _ := newTestAgent(t, client, nil)

	collected := collect(t, mustSubmit(t, agent, "what is a semaphore?"))

	const want = "A semaphore counts."
	if got := eventTexts(collected, EventTextDelta); got != want {
		t.Fatalf("the surface was streamed %q, want %q", got, want)
	}
	if got := eventTexts(collected, EventReasoning); got != "the user wants a definition" {
		t.Fatalf("the working reached the surface as %q", got)
	}
	if got := messageText(lastMessage(agent)); got != want {
		t.Fatalf("the transcript kept %q, want %q", got, want)
	}
	for _, message := range messagesOf(agent) {
		if strings.Contains(messageText(message), "<think") {
			t.Fatalf("the tag reached the transcript as a %s message", message.Role)
		}
	}
}

// AND WORKING CARVED OUT OF THE ANSWER CHANNEL IS NEVER REPLAYED. It arrived
// under no reasoning field, so there is none to send it back under, and the
// encoder refuses an unnamed field outright rather than guess — which would
// fail the very next request of the conversation
// ([provider.MessageReasoning], [reasoningBuffer.write]).
func TestWorkingCarvedOutOfTheAnswerIsNotReplayedToTheModel(t *testing.T) {
	client, err := provider.NewClient(provider.Config{
		APIKey: "k", BaseURL: "http://provider.test", Model: "test/model",
		HTTPClient: fakeHTTP(eventStreamOf(
			`{"choices":[{"index":0,"delta":{"role":"assistant","content":"<think>working</think>A semaphore counts."},"finish_reason":"stop"}]}`,
		)),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	agent, _ := newTestAgent(t, client, nil)
	collect(t, mustSubmit(t, agent, "what is a semaphore?"))

	agent.mu.Lock()
	defer agent.mu.Unlock()
	for index, carried := range agent.messageReasoning {
		if carried.Text != "" && carried.Field == "" {
			t.Fatalf("message %d carries working with no wire field to replay it under: %q",
				index, carried.Text)
		}
	}
}
