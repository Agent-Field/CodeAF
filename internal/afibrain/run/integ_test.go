package run

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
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
