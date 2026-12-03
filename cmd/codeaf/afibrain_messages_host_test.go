package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// messagesBrain is a brain that also serves Afi's messages.
type messagesBrain struct {
	hostBrain
	wire.Messages
}

// THE LIVE HOST KEEPS THE BRAIN'S MESSAGES: wrapping it to name the live model
// (afi.brain.status) must not hide afi.messages, or the app never offers
// replies, threads and reactions.
func TestAfiHostKeepsMessagesWhenItNamesTheLiveModel(t *testing.T) {
	h := &afiHost{brain: messagesBrain{}, modelNow: func() string { return "a-model" }}
	b, on := h.Brain()
	if !on {
		t.Fatal("the host is off")
	}
	if _, ok := b.(wire.Messages); !ok {
		t.Fatalf("the hosted brain %T hides its messages", b)
	}
	h2 := &afiHost{brain: hostBrain{}, modelNow: func() string { return "a-model" }}
	if b, _ := h2.Brain(); b != nil {
		if _, ok := b.(wire.Messages); ok {
			t.Fatal("a brain without messages must not claim them")
		}
	}
}
