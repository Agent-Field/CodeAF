package brain_test

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// A CHANNEL ANSWER KNOWS THE CHANNEL'S THREADS: asked "what's open here?",
// Afi answers from the threads the channel holds and is told not to invent
// others (a live run without them made up a budget sign-off).
func TestChannelPostIsAnsweredFromTheChannelsThreads(t *testing.T) {
	w := newWorld(t)
	w.comp.replies = []string{"The Boston trip is the one open."}
	if _, err := w.b.ChannelPost(ctx, personal, wire.ChannelPostParams{ID: w.travel.ID, Text: "What's open here?"}); err != nil {
		t.Fatal(err)
	}
	user := w.comp.reqs[len(w.comp.reqs)-1].User
	if !strings.Contains(user, "Threads in #travel") || !strings.Contains(user, "Boston trip") {
		t.Fatalf("the prompt does not carry the channel's threads:\n%s", user)
	}
	if !strings.Contains(user, "Only these") {
		t.Fatalf("the prompt does not keep Afi to the channel's threads:\n%s", user)
	}
}
