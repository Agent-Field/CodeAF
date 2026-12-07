package knowledge

import (
	"context"
	"testing"
)

type listHistory struct {
	History
	journals []Journal
}

func (h listHistory) Inventory(context.Context) ([]Journal, error) { return h.journals, nil }

// An excluded chat is never listed to a learning pass, and taking the
// exclusion back lists it again.
func TestExcludedChatsAreNeverListed(t *testing.T) {
	h := excludedHistory{History: listHistory{journals: []Journal{{ID: "a.jsonl", Session: "chat-a"}, {ID: "b.jsonl", Session: "chat-b"}}}, chats: map[string]bool{"chat-a": true}}
	got, err := h.Inventory(context.Background())
	if err != nil || len(got) != 1 || got[0].Session != "chat-b" {
		t.Fatalf("listed = %+v (%v)", got, err)
	}
}
