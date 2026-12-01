package serve

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
	"github.com/coder/websocket"
)

func TestOrgPhoneFeedHostedAskAndTitle(t *testing.T) {
	rg := newHostedRig(t)
	chat := rg.create(t, "abir")
	hostedGrant(t, rg, "abir", chat, "santosh", "view")
	read := func(who, path string) phonefeed.Page {
		t.Helper()
		w := rg.send(who, http.MethodGet, path, nil, nil)
		var p phonefeed.Page
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &p) != nil {
			t.Fatalf("%s %s: %d %s", who, path, w.Code, w.Body)
		}
		return p
	}
	needs := "/v1/phone/needs"
	changes := "/v1/phone/changes?cursor="
	ownerBase := read("abir", needs).Cursor
	guestBase := read("santosh", needs).Cursor
	rg.host.setTitle(chat, "Choose the wood")
	rg.host.mu.Lock()
	rg.host.phoneQuestions = map[string]any{chat: map[string]any{
		"id": 7, "title": "Cedar or birch?", "at": "2026-11-24T00:01:00Z",
	}}
	rg.host.mu.Unlock()

	askID := chat + "/team-ask-7"
	isAsk := func(row phonefeed.Row) bool {
		return row.ID == askID && row.Kind == "decision" && row.State == "waiting" &&
			row.Title == "Cedar or birch?" && row.Object == (phonefeed.Ref{Kind: "chat", ID: chat})
	}
	hasTitle := func(p phonefeed.Page) bool {
		return slices.ContainsFunc(p.Events, func(e phonefeed.Event) bool {
			return e.Kind == "changed" && e.Row != nil && e.Row.Kind == "hosted_title" &&
				e.Row.Object.ID == chat && e.Row.Title == "Choose the wood"
		})
	}
	owner := read("abir", changes+url.QueryEscape(ownerBase))
	if !slices.ContainsFunc(read("abir", needs).Rows, isAsk) ||
		!slices.ContainsFunc(owner.Events, func(e phonefeed.Event) bool {
			return e.Kind == "new_ask" && e.Row != nil && isAsk(*e.Row)
		}) {
		t.Error("the owner's hosted ask is missing from Needs or Changes")
	}
	if !hasTitle(owner) || !hasTitle(read("santosh", changes+url.QueryEscape(guestBase))) {
		t.Error("the new title is missing from Changes for the owner or the authorized guest")
	}
	if slices.ContainsFunc(read("santosh", needs).Rows, isAsk) {
		t.Error("a read-only guest was asked to answer someone else's question")
	}
	rg.host.mu.Lock()
	delete(rg.host.phoneQuestions, chat)
	rg.host.mu.Unlock()
	if !slices.ContainsFunc(read("abir", changes+url.QueryEscape(owner.Cursor)).Events, func(e phonefeed.Event) bool {
		return e.Kind == "removed" && e.ID == askID
	}) {
		t.Error("the resolved hosted ask was not removed from Changes")
	}
	if rg.host.wireRequests(chat) != 0 {
		t.Error("reading the feed opened the chat")
	}
}

func TestOrgHostedAnswerAppearsInPhoneReceipts(t *testing.T) {
	rg := newHostedRig(t)
	chat := rg.create(t, "abir")
	opened := recordGuestHostWires(rg)
	srv := httptest.NewServer(rg.h)
	defer srv.Close()
	client, _, err := websocket.Dial(t.Context(), wireURL(srv, chat)+"?phone_receipts=1",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + rg.tokens["abir"]}}})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseNow()
	host, _ := guestReceive(t, opened)
	guestWrite(t, client, guestTestHello)
	guestFrame(t, guestHostLine(t, host))

	sendAnswer := func(id int) {
		t.Helper()
		guestWrite(t, client, fmt.Sprintf(`{"kind":"call","id":%d,"method":"ResolveQuestion","payload":{"answer":{"kind":"ask","id":7,"key":"1"}}}`+"\n", id))
		if call := guestFrame(t, guestHostLine(t, host)); call.Method != "ResolveQuestion" {
			t.Fatalf("host call = %+v", call)
		}
	}
	sendResult := func(raw string) {
		t.Helper()
		if err := host.conn.Write(t.Context(), websocket.MessageBinary, []byte(raw+"\n")); err != nil {
			t.Fatal(err)
		}
		guestFrame(t, guestRead(t, client, 5*time.Second))
	}
	history := func(who string) []phoneops.HistoryRow {
		t.Helper()
		w := rg.send(who, http.MethodGet, "/v1/phone/receipts", nil, nil)
		var page phoneops.HistoryPage
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatalf("receipt history: %d %s", w.Code, w.Body)
		}
		return page.Rows
	}

	sendAnswer(1)
	sendResult(`{"kind":"result","id":1,"error":"That answer is unavailable."}`)
	if rows := history("abir"); len(rows) != 0 {
		t.Fatalf("refused answer wrote a receipt: %+v", rows)
	}
	sendAnswer(2)
	sendResult(`{"kind":"result","id":2,"method":"ResolveQuestion","payload":{"id":7,"subject":"Cedar or birch?"}}`)
	sendAnswer(3)
	sendResult(`{"kind":"result","id":3}`)

	rows := history("abir")
	if len(rows) != 1 {
		t.Fatalf("answered Org ask receipts = %+v, want one", rows)
	}
	row := rows[0]
	if row.Method != "phone.decide" || row.State != "accepted" || row.Kind != "ask" ||
		row.Subject != "Cedar or birch?" {
		t.Fatalf("receipt row = %+v", row)
	}
	w := rg.send("abir", http.MethodGet, "/v1/phone/receipt?key="+url.QueryEscape(row.Key), nil, nil)
	var receipt phoneops.Result
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &receipt) != nil ||
		len(receipt.Items) != 1 || receipt.Items[0].State != "accepted" ||
		receipt.Items[0].ID != chat+"/team-ask-7" || receipt.Items[0].Subject != row.Subject {
		t.Fatalf("full receipt: %d %s", w.Code, w.Body)
	}
	if rows := history("santosh"); len(rows) != 0 {
		t.Fatalf("receipt leaked across callers: %+v", rows)
	}
}
