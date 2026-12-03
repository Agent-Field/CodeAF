package brain_test

import (
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Dismissing a thread teaches Afi: it records a suppress policy for the
// thread's kind and sender, which memory.Quiet reads back.
func TestThreadDismissRecordsAPolicyForItsKindAndSender(t *testing.T) {
	w := newWorld(t)
	sig, _, err := w.st.InsertSignal(ctx, ab.Signal{Source: ab.SourceGmail, ExternalID: "m-digest", Scope: personal,
		OccurredAt: *w.now, ReceivedAt: *w.now, Actors: []string{"Ledgerly Community <digest@ledgerly.example>"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.st.SetSignalTriage(ctx, personal, sig.ID, nil, w.loose.ID); err != nil {
		t.Fatal(err)
	}
	cur, _ := w.st.GetTopic(ctx, personal, w.loose.ID)
	if _, err := w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: cur.ID, Rev: cur.Rev, Act: "dismiss"}); err != nil {
		t.Fatal(err)
	}
	ps, err := w.st.PoliciesFor(ctx, personal, memory.ActionThreadShow)
	if err != nil || len(ps) != 1 || ps[0].Effect != store.EffectSuppress || ps[0].Origin != store.PolicyDismissal ||
		ps[0].Match["kind"] != string(cur.Kind) || ps[0].Match["sender"] != "digest@ledgerly.example" {
		t.Fatalf("dismissal policies = %+v %v", ps, err)
	}
	if other, _ := w.st.PoliciesFor(ctx, acme, memory.ActionThreadShow); len(other) != 0 {
		t.Fatalf("the dismissal leaked into another scope: %+v", other)
	}
	if memory.Quiet(ps, cur.Kind, []string{"digest@ledgerly.example"}, w.now.Add(time.Hour)) {
		t.Fatal("one dismissal already quiets the sender")
	}
}
