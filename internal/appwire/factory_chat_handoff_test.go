package appwire

import (
	"context"
	"encoding/json"
	"testing"
)

type chatHandoffEngine struct {
	actorEngine
	agent string
}

func (e *chatHandoffEngine) FactoryChatHandoff(_ context.Context, agent string, p FactoryJobCreateParams) (FactoryJobActed, error) {
	e.agent = agent
	return e.FactoryJobCreate(context.Background(), p)
}

func TestFactoryChatHandoffRequiresAnOwnerAndOnlyQueues(t *testing.T) {
	e := &chatHandoffEngine{}
	valid := `{"agent":"chat","factory":"f","repo":"o/r","title":"Continue this","assignee":"alice"}`
	if _, err := Call(e, "factory.chat_handoff", json.RawMessage(valid)); err != nil || e.agent != "chat" {
		t.Fatalf("handoff did not reach the producer: %v, agent=%s", err, e.agent)
	}
	for _, bad := range []string{
		`{"agent":"chat","factory":"f","repo":"o/r","title":"Continue this"}`,
		`{"agent":"chat","factory":"f","repo":"o/r","title":"Continue this","assignee":"alice","start":"now"}`,
	} {
		if _, err := Call(e, "factory.chat_handoff", json.RawMessage(bad)); codeOf(err) != CodeBadParams {
			t.Fatalf("handoff admitted %s: %v", bad, err)
		}
	}
}
