package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// AN ORDER CAN BE MADE SWITCHED OFF AND EDITED: a copy is reviewed before it
// runs, and its schedule and brief change at the revision read. New words
// earn nothing: a trusted order whose brief changes asks first again.
func TestAStandingOrderIsMadeOffAndEdited(t *testing.T) {
	off := false
	o := factory.WorkstreamOrder{ID: "or_1", WS: "ws", Title: "Brief", Does: "Write the brief.", Every: "0 9 * * 1", Zone: "UTC", On: off, Rev: 3, TrustOverride: factory.OrderTrustTrusted}
	edited, err := o.Edited(factory.WorkstreamOrderNew{When: "every 0 8 * * 1", Does: "Write the brief and the risks."}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if edited.Every != "0 8 * * 1" || edited.Does != "Write the brief and the risks." || edited.On || edited.Rev != 4 || edited.TrustOverride != factory.OrderTrustAsksFirst {
		t.Fatalf("edited = %+v", edited)
	}
	if _, err := o.Edited(factory.WorkstreamOrderNew{When: "tomorrow", Does: "x"}, time.Now()); err == nil {
		t.Fatal("an edit with no repeating schedule was taken")
	}
}
