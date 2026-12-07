package main

import (
	"context"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
)

// AN ORGANIZATION'S REMINDER IS AFI'S CURRENT TRUTH TOO: each waiting line
// the server lists is one thread in Today, kept by the engine; a line the
// person dismissed in Today is answered as dismissed, a line no longer
// listed leaves, and the engine's own orders' sync never takes it out.
func TestAnOrganizationsLinesAreThreadsInToday(t *testing.T) {
	backend, _, _ := ordersBackend(t)
	today := saidBrain(t, backend)
	line := func(order, text string, run int64) appwire.OrgOrderSaidLine {
		return appwire.OrgOrderSaidLine{WS: "ws_1", WSName: "Party", Order: order, Title: "T " + order, Kind: factory.OrderKindReminder,
			OrderSaid: factory.OrderSaid{Run: run, Text: text, At: "2026-12-01T09:00:00Z"}}
	}
	if dismissed := backend.ProjectOrgOrdersSaid("c1", []appwire.OrgOrderSaidLine{line("or_1", "Send the head count.", 1), line("or_2", "Book the band.", 2)}); len(dismissed) != 0 {
		t.Fatalf("dismissed before anything was dismissed: %v", dismissed)
	}
	rows := todayNeedsYou(t, today)
	if len(rows) != 2 {
		t.Fatalf("today = %+v", rows)
	}
	backend.syncOrderSaidInbox()
	if rows := todayNeedsYou(t, today); len(rows) != 2 {
		t.Fatalf("the engine's own sync took an organization's line out of Today: %+v", rows)
	}
	var band wire.ThreadRow
	for _, r := range rows {
		if ab.Plain(r.Fact) == "Book the band." {
			band = r
		}
	}
	if _, err := today.ThreadAct(context.Background(), ab.ScopePersonal, wire.ThreadActParams{ID: band.ID, Rev: band.Rev, Act: "dismiss"}); err != nil {
		t.Fatal(err)
	}
	dismissed := backend.ProjectOrgOrdersSaid("c1", []appwire.OrgOrderSaidLine{line("or_1", "Send the head count.", 1), line("or_2", "Book the band.", 2)})
	if dismissed["or_2"] != 2 || len(dismissed) != 1 {
		t.Fatalf("dismissed = %v", dismissed)
	}
	backend.CloseOrgOrderSaid("c1", "ws_1", "or_1", 1)
	if rows := todayNeedsYou(t, today); len(rows) != 0 {
		t.Fatalf("today after both = %+v", rows)
	}
	backend.ProjectOrgOrdersSaid("c1", []appwire.OrgOrderSaidLine{line("or_3", "Call the venue.", 1)})
	backend.ProjectOrgOrdersSaid("c1", nil)
	if rows := todayNeedsYou(t, today); len(rows) != 0 {
		t.Fatalf("a line no longer listed stays: %+v", rows)
	}
}
