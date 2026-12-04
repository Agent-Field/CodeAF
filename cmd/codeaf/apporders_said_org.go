package main

// ── codeaf app: AN ORGANIZATION'S REMINDER OR WATCH, IN AFI'S TODAY ─────────
//
// An organization's reminders and watches are kept and fired by its server
// (factory's workstream_order_said.go), which keeps what each said for the
// person who made it. The desk lists those lines in the Inbox from
// factory.org_orders_said; as the list passes through here, each line is put
// in Afi's Today as one thread (internal/afibrain/orderline), keyed
// "org:<connection>/<ws>/<order>" so it never meets an order of this
// computer's own. Today is a projection here too, never a second store: the
// server's list is the truth, a line it no longer lists leaves, and a thread
// the person dismissed in Today is answered as dismissed, which the wire
// layer passes on to the server.

import (
	"context"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/orderline"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/redact"
)

var _ appwire.OrgOrderSaidProjector = (*appBackend)(nil)

// orgOrderSaidPrefix begins every organization order's Today key.
const orgOrderSaidPrefix = "org:"

// orgOrderSaidKey is an organization order's key in Today.
func orgOrderSaidKey(conn, ws, order string) string {
	return orgOrderSaidPrefix + strings.TrimSpace(conn) + "/" + strings.TrimSpace(ws) + "/" + strings.TrimSpace(order)
}

// ProjectOrgOrdersSaid puts conn's waiting lines in Today and answers, by
// order, the run of each line the person already dismissed there.
func (b *appBackend) ProjectOrgOrdersSaid(conn string, lines []appwire.OrgOrderSaidLine) map[string]int64 {
	dismissed := map[string]int64{}
	brain := b.afiStore()
	if brain == nil {
		return dismissed
	}
	ctx := context.Background()
	appOrderSaidMu.Lock()
	defer appOrderSaidMu.Unlock()
	listed := map[string]bool{}
	for _, l := range lines {
		key := orgOrderSaidKey(conn, l.WS, l.Order)
		listed[key] = true
		at, _ := time.Parse(time.RFC3339Nano, l.At)
		placed, err := orderline.Put(ctx, brain, orderline.Line{Order: key, Title: l.Title, Text: redact.Secrets(strings.TrimSpace(l.Text)), Run: l.Run, At: at})
		if err == nil && placed.Dismissed {
			dismissed[l.Order] = l.Run
		}
	}
	// A line the server no longer lists (dismissed elsewhere, the order
	// gone) leaves Today.
	if open, err := orderline.Open(ctx, brain); err == nil {
		mine := orgOrderSaidPrefix + strings.TrimSpace(conn) + "/"
		for _, key := range open {
			if strings.HasPrefix(key, mine) && !listed[key] {
				_ = orderline.Close(ctx, brain, key)
			}
		}
	}
	return dismissed
}

// CloseOrgOrderSaid takes an organization order's lines up to run out of
// Today, once dismissed in the Inbox.
func (b *appBackend) CloseOrgOrderSaid(conn, ws, order string, run int64) {
	if brain := b.afiStore(); brain != nil {
		_ = orderline.CloseUpTo(context.Background(), brain, orgOrderSaidKey(conn, ws, order), run)
	}
}
