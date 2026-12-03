package run

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// refundJSON is the Dot week's refund, as the cassette records it: the next
// step is Air Canada's.
const refundJSON = `{"kind":"expense","needs_you":false,"noise":false,"importance":1,"deadline":null,"expires":null,"commitment":null,
"topic":{"key":"refund:QXZ7KP","title":"Air Canada refund","match":null},"facts":[{"slot":"amount","value":"C$640.28","confidence":0.9}],
"question":null,"options":[],"recommended":null,"watch_ids":[],"reopen":false,
"next":{"step":"Air Canada confirms the refund","owner":"@aircanada"},"confidence":0.9}`

// THE MODEL'S NEXT STEP REACHES THE THREAD: an @handle's step leaves the
// thread waiting on them.
func TestStepCarriesTheModelsNextStep(t *testing.T) {
	g := newRig(t)
	g.model.answers["Refund in progress"] = refundJSON
	g.src.push(mail("m-refund", "Refund in progress · QXZ7KP", "A refund of C$640.28 is on its way.", nil, t0))
	g.step()
	ts := g.openThreads()
	if len(ts) != 1 {
		t.Fatalf("threads = %+v", ts)
	}
	if ts[0].Next.Owner != "@aircanada" || ts[0].Next.Step != "Air Canada confirms the refund" || ts[0].State != ab.StateWaitingOthers {
		t.Fatalf("refund next %+v state %s, want waiting on @aircanada", ts[0].Next, ts[0].State)
	}
}

// travelJSON is a travel thread keyed by the subject's first word.
func travelJSON(key, title string) string {
	return `{"kind":"travel","needs_you":false,"noise":false,"importance":1,"topic":{"key":"` + key + `","title":"` + title + `","match":null},"facts":[],"confidence":0.9}`
}

// A MOVE THE PERSON MADE IN THE DESK IS THE MOVE THE RUNNER FOLLOWS: the
// brain records it and placement reads it back, by the sender's address
// even when the mail names them "Name <address>".
func TestStepPlacesByTheMoveThePersonMade(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	b := brain.New(brain.Deps{Store: g.st, Now: func() time.Time { return g.now }})
	flights, err := g.st.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindGeneric, Class: ab.ClassCollection,
		Key: "channel:flights", Title: "flights", Origin: ab.OriginAuto})
	if err != nil {
		t.Fatal(err)
	}
	// #travel is the area's channel, so only the learned move can send the
	// next booking to #flights.
	if _, err := g.st.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindGeneric, Class: ab.ClassCollection,
		Key: "channel:travel", Title: "travel", Origin: ab.OriginAuto}); err != nil {
		t.Fatal(err)
	}
	g.model.answers["Booking AAA111"] = travelJSON("booking:AAA111", "Boston trip")
	g.model.answers["Booking BBB222"] = travelJSON("booking:BBB222", "Denver trip")
	first := mail("m-aaa", "Booking AAA111", "Your trip.", nil, t0)
	first.Actors = []string{"Air Canada <info@aircanada.example>"}
	g.src.push(first)
	g.step()
	ts := g.openThreads()
	if len(ts) != 1 {
		t.Fatalf("threads = %+v", ts)
	}
	if _, err := b.ThreadAct(ctx, ab.ScopePersonal, wire.ThreadActParams{ID: ts[0].ID, Rev: ts[0].Rev, Act: "move", Channel: flights.ID}); err != nil {
		t.Fatal(err)
	}
	g.now = g.now.Add(time.Hour)
	second := mail("m-bbb", "Booking BBB222", "Another trip.", nil, g.now)
	second.Actors = []string{"AIR CANADA <Info@AirCanada.example>"}
	g.src.push(second)
	g.step()
	got, err := g.st.FindOpenByKey(ctx, ab.ScopePersonal, "booking:BBB222")
	if err != nil || got.Channel != flights.ID {
		t.Fatalf("second booking lives in %q (%v), want #flights by the learned move", got.Channel, err)
	}
}

// ONLY A MOMENT THAT NEEDS YOU INTERRUPTS: the same-day cancellation pings
// once; a later update on that still time-critical thread (no new question)
// reaches the home chat but does not ping again.
func TestStepPingsForTheNeedNotForEveryUpdate(t *testing.T) {
	g := newRig(t)
	g.model.answers["booking B1 "] = cancelJSON(1)
	g.src.push(mail("m-cancel-1", "Your booking B1 has been cancelled", "Refund pending.", nil, t0))
	if res := g.step(); res.Pings != 1 {
		t.Fatalf("cancellation step = %+v, want one ping", res)
	}
	g.now = g.now.Add(10 * time.Minute)
	g.model.answers["Flight status B1"] = `{"kind":"travel","needs_you":false,"importance":3,"topic":{"key":"booking:B1","title":"Trip 1","match":null},
"facts":[{"slot":"status","value":"on time","confidence":0.9}],"confidence":0.9}`
	g.src.push(mail("m-status-1", "Flight status B1: on time", "Departs on time.", nil, g.now))
	res := g.step()
	if res.Pings != 0 || len(g.pings) != 1 {
		t.Fatalf("update step = %+v (pings %v), want no second ping", res, g.pings)
	}
}
