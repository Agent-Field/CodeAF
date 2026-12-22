package main

import (
	"testing"
	"time"
)

// A MESSAGE QUEUED BEHIND A CHAT PICTURE REQUEST IS SENT WHEN THE REQUEST IS
// OVER (review round 5): the queue's send is refused busy while the request
// runs and the message goes back on the queue; the request's end sends it,
// with no reply ending to do so.
func TestAMessageQueuedBehindAPictureRequestIsSentWhenItIsOver(t *testing.T) {
	conv := &fakeConversation{}
	backend, _, agent := workBackend(t, conv)
	a, err := backend.find(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	live := backend.liveOf(a)
	conv.mu.Lock()
	before := len(conv.texts)
	conv.mu.Unlock()
	backend.locked(func() {
		a.pictureRequest = "req-1"
		a.queueN++
		a.queue = append(a.queue, appQueued{id: "q1", text: "after the picture", clientID: "c1"})
	})
	backend.sendQueued(a, live)
	if got := backend.queued(a); len(got) != 1 || got[0].Text != "after the picture" {
		t.Fatalf("the queue while the picture runs is %+v", got)
	}
	backend.pictureRequestOver(a, live)
	deadline := time.Now().Add(10 * time.Second)
	for {
		conv.mu.Lock()
		sent := append([]string(nil), conv.texts[before:]...)
		conv.mu.Unlock()
		if len(sent) > 0 {
			if sent[0] != "after the picture" {
				t.Fatalf("sent %q", sent)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the queued message waits after the picture request ended: %+v", backend.queued(a))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := backend.queued(a); len(got) != 0 {
		t.Fatalf("the queue after the send is %+v", got)
	}
}
