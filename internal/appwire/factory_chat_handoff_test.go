package appwire

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type chatHandoffEngine struct {
	actorEngine
	agent    string
	quoteFor FactoryJobCreateParams
}

func (e *chatHandoffEngine) FactoryChatHandoff(_ context.Context, agent string, p FactoryJobCreateParams) (FactoryJobActed, error) {
	e.agent = agent
	return e.FactoryJobCreate(context.Background(), p)
}

func TestFactoryChatHandoffRequiresAnAssigneeAndAQuoteToStart(t *testing.T) {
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

func (e *chatHandoffEngine) FactoryChatHandoffQuote(_ context.Context, agent string, p FactoryJobCreateParams) (api.ChatHandoffQuote, error) {
	e.agent, e.quoteFor = agent, p
	return api.ChatHandoffQuote{ID: "quote", CapUSD: 4}, nil
}

func TestFactoryChatHandoffForwardsAStartNowQuote(t *testing.T) {
	e := &chatHandoffEngine{}
	params := json.RawMessage(`{"agent":"chat","factory":"f","repo":"o/r","title":"Continue this","assignee":"alice","start":"now","client_id":"6713e10a-fb0b-443e-b9b1-2b3f15cb4c53"}`)
	if _, err := Call(e, chatHandoffQuoteMethod, params); err != nil || e.agent != "chat" || e.quoteFor.Start != "now" || e.quoteFor.ClientID == "" {
		t.Fatalf("quote did not reach the producer: %+v, %v", e.quoteFor, err)
	}
	ask := append(append([]byte(nil), params[:len(params)-1]...), []byte(`,"quote_id":"quote"}`)...)
	if _, err := Call(e, "factory.chat_handoff", ask); err != nil || e.agent != "chat" {
		t.Fatalf("approved handoff did not reach the producer: %v", err)
	}
	if len(e.got) != 1 {
		t.Fatalf("approved handoff calls = %+v", e.got)
	}
	got := e.got[0].(FactoryJobCreateParams)
	if got.HandoffQuote != "quote" || got.ClientID != e.quoteFor.ClientID {
		t.Fatalf("approved handoff did not keep the quote and client id: %+v", got)
	}
}
