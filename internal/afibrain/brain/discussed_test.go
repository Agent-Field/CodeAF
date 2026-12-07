package brain_test

import (
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	"github.com/Agent-Field/codeaf/internal/afibrain/run"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

var _ run.Discusser = (*brain.Brain)(nil)

// A THREAD IS DISCUSSED once the person quoted it in the home chat or wrote
// on it; Afi's own posts do not count, and another scope cannot ask.
func TestDiscussedIsAQuoteOrAPersonsPost(t *testing.T) {
	w := newWorld(t)
	w.post(t, w.loose.ID, "Dentist booked.")
	for _, id := range []string{w.trip.ID, w.offer.ID, w.loose.ID} {
		if d, err := w.b.Discussed(ctx, personal, id); err != nil || d {
			t.Fatalf("%s discussed %v %v before anyone spoke", id, d, err)
		}
	}
	if _, err := w.b.HomeSend(ctx, personal, wire.HomeSendParams{Text: "can I still rebook?", QuotedThreadID: w.trip.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.b.ThreadReply(ctx, personal, w.offer.ID, "what does it cost?"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{w.trip.ID: true, w.offer.ID: true, w.loose.ID: false} {
		if d, err := w.b.Discussed(ctx, personal, id); err != nil || d != want {
			t.Fatalf("%s discussed %v %v, want %v", id, d, err, want)
		}
	}
	if _, err := w.b.Discussed(ctx, acme, w.trip.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another scope read a thread: %v", err)
	}
}
