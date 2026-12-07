package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

// saidEngine answers the server's said list and keeps Afi's Today threads.
type saidEngine struct {
	orgAccessEngine
	said      string
	today     []OrgOrderSaidLine
	inToday   map[string]bool // dismissed in Today, by order
	closedTo  map[string]int64
	projected string
}

func (e *saidEngine) FactoryOrgCall(ctx context.Context, conn string, req OrgRequest, out any) error {
	_ = e.orgAccessEngine.FactoryOrgCall(ctx, conn, req, out)
	if req.Method == http.MethodGet && req.Path == "/v1/orders/said" {
		return json.Unmarshal([]byte(e.said), out)
	}
	return json.Unmarshal([]byte(`{}`), out)
}

func (e *saidEngine) ProjectOrgOrdersSaid(conn string, lines []OrgOrderSaidLine) map[string]int64 {
	e.projected, e.today = conn, lines
	dismissed := map[string]int64{}
	for _, l := range lines {
		if e.inToday[l.Order] {
			dismissed[l.Order] = l.Run
		}
	}
	return dismissed
}

func (e *saidEngine) CloseOrgOrderSaid(conn, ws, order string, run int64) {
	if e.closedTo == nil {
		e.closedTo = map[string]int64{}
	}
	e.closedTo[conn+"/"+ws+"/"+order] = run
}

// AN ORGANIZATION'S REMINDER OR WATCH SAYS ITS LINE TO ITS MAKER, never as a
// task: the desk reads the lines (factory.org_orders_said) for Needs you, and
// the engine puts each in Afi's Today as one thread. A line dismissed in
// Today is dismissed on the server too and left out; one dismissed in the
// Inbox (factory.org_order_said_dismiss) leaves Today.
func TestOrganizationOrdersSaidReachTheInboxAndToday(t *testing.T) {
	e := &saidEngine{said: `{"lines":[{"ws":"ws_1","ws_name":"Party","order":"or_1","title":"Head count","kind":"reminder","run":1,"text":"Send it.","at":"2026-12-01T09:00:00Z"},` +
		`{"ws":"ws_1","ws_name":"Party","order":"or_2","title":"Venue","kind":"watch","run":3,"text":"It came.","at":"2026-12-01T10:00:00Z"}]}`,
		inToday: map[string]bool{"or_2": true}}
	if !slices.Contains(withFactoryOrgOrdersFeature(Hello{}, e).Features, FeatureOrgOrderReminders) {
		t.Fatal("hello does not say org_order_reminders")
	}
	got, err := methods["factory.org_orders_said"].call(e, json.RawMessage(`{"connection":"c1"}`))
	if err != nil {
		t.Fatal(err)
	}
	said := got.(*OrgOrdersSaid)
	if len(said.Lines) != 1 || said.Lines[0].Order != "or_1" || e.projected != "c1" || len(e.today) != 2 {
		t.Fatalf("lines = %+v, today %+v", said, e.today)
	}
	if n := len(e.got); n != 2 || e.got[1].Method != http.MethodPost || e.got[1].Path != "/v1/workstreams/ws_1/orders/or_2/said/dismiss" {
		t.Fatalf("requests = %+v", e.got)
	}
	e.got = nil
	if _, err := methods["factory.org_order_said_dismiss"].call(e, json.RawMessage(`{"connection":"c1","ws":"ws_1","id":"or_1","run":1}`)); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(e.got[0].Body)
	if e.got[0].Path != "/v1/workstreams/ws_1/orders/or_1/said/dismiss" || string(body) != `{"run":1}` || e.closedTo["c1/ws_1/or_1"] != 1 {
		t.Fatalf("dismiss = %+v %s %v", e.got, body, e.closedTo)
	}
}

// An organization's order create carries a reminder's and a watch's words.
func TestOrganizationOrderCreateTakesAReminderAndAWatch(t *testing.T) {
	e := &orgAccessEngine{}
	if _, err := methods["factory.org_workstream_order_create"].call(e, json.RawMessage(`{"connection":"c1","ws":"ws_1","kind":"watch","when":"every 1h","says":"It came.","condition":"a reply came","look":{"afi":true},"once":true,"budget_per_run_usd":0.2,"on":false}`)); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(e.got[0].Body)
	var sent map[string]any
	_ = json.Unmarshal(body, &sent)
	look, _ := sent["look"].(map[string]any)
	if sent["kind"] != "watch" || sent["says"] != "It came." || sent["condition"] != "a reply came" || look["afi"] != true || sent["once"] != true {
		t.Fatalf("body = %s", body)
	}
	if _, err := methods["factory.org_workstream_order_create"].call(e, json.RawMessage(`{"connection":"c1","ws":"ws_1","kind":"reminder","when":"in 2h"}`)); wireCode(t, err) != CodeBadParams {
		t.Fatalf("a reminder with no line: %v", err)
	}
}
