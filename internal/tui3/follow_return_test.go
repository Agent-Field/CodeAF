package tui3

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/session"
)

func TestReportAfterReturningToHostedConversation(t *testing.T) {
	a := newTestApp(&fakeAgent{model: "m"})
	turns := make(chan Following, 1)
	started := make(chan struct{}, 1)
	a.link = LinkSeam{Follow: func() <-chan Following {
		select {
		case started <- struct{}{}:
		default:
		}
		return turns
	}}
	original := a.front()
	waiting := a.watchFollowing()
	stopped := make(chan struct{})
	go func() { defer close(stopped); waiting() }()
	<-started
	side := a.detachConversation()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		close(turns)
		t.Fatal("detached tab still waiting for the next report")
	}
	a.attachConversation(Conversation{Agent: &fakeAgent{model: "other"}, Link: &LinkSeam{}}, nil)
	a.detachConversation()
	a.attachConversation(original, side)

	events := make(chan session.Event, 3)
	events <- session.Event{Kind: session.EventTextDelta, Text: "The worker finished."}
	events <- session.Event{Kind: session.EventAssistantDone}
	events <- session.Event{Kind: session.EventTurnDone}
	close(events)
	turns <- Following{Events: events}
	close(turns)
	drive(t, a, runCmd(a.watchFollowing())...)
	count := 0
	for _, e := range a.entries {
		if e.kind == entryAssistant && e.text == "The worker finished." {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("rendered the worker report %d times, want once", count)
	}
}
