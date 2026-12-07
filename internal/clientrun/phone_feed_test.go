package clientrun

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

type phoneInboxEngine struct {
	*engine
	items []appwire.InboxItem
}

func (e *phoneInboxEngine) ListInbox(list, _ string) ([]appwire.InboxItem, appwire.InboxCounts, error) {
	if list == appwire.InboxWaiting {
		return e.items, appwire.InboxCounts{}, nil
	}
	return nil, appwire.InboxCounts{}, nil
}

func TestPhonePersonalFeedScopesDecisionsToHeldChats(t *testing.T) {
	g := newRig(t)
	enrollment := g.enroll(t, []string{"inbox.list"}, clientproto.MethodAnswer)
	e := &phoneInboxEngine{engine: g.e, items: []appwire.InboxItem{
		{ID: chat + "/ask", List: "waiting", Ask: appwire.Ask{ID: "ask", Agent: chat, Irreversible: true}},
		{ID: otherChat + "/ask", List: "waiting", Ask: appwire.Ask{ID: "ask", Agent: otherChat}},
	}}
	g.r.cfg.Engine = e
	g.r.cfg.LocalChats = func() ([]string, bool) { return []string{chat}, true }
	c := Client{ID: enrollment.Device, Ver: enrollment.Ver, Methods: enrollment.Methods, Reads: enrollment.Reads}
	list, err := g.dir.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	read := func(method string, p phonefeed.Params) phonefeed.Page {
		t.Helper()
		out := g.r.liveRead(c, list, clientproto.LiveRequest{Method: method, Params: mustJSON(p)})
		var page phonefeed.Page
		if err := json.Unmarshal(out.Result, &page); err != nil || out.Error != "" {
			t.Fatalf("read: %+v, %v", out, err)
		}
		return page
	}
	p := read("phone.needs", phonefeed.Params{})
	if len(p.Rows) != 1 || p.Rows[0].ID != chat+"/ask" || len(p.Rows[0].Guards) != 1 || p.Rows[0].Guards[0] != "face_id" {
		t.Fatalf("page: %+v", p)
	}
	e.items = nil
	delta := read("phone.changes", phonefeed.Params{Cursor: p.Cursor})
	if len(delta.Events) != 1 || delta.Events[0].Kind != "removed" {
		t.Fatalf("delta: %+v", delta)
	}
}
