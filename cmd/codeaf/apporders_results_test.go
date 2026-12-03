package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A Morning brief run says what it did: its words come back without cause
// markers, with anchors where each caused sentence ends, and its acting calls
// come back as results. A call that only read is not a result.
func TestMorningBriefRunCarriesAnchorsAndResults(t *testing.T) {
	backend, _, store := ordersBackend(t)
	order, err := store.Create(automation.Automation{
		Title: "Morning brief", Schedule: automation.Schedule{Every: "1h", Zone: "UTC"},
		Action:    automation.Action{Do: automation.MorningBriefStarter, MorningBriefProject: "personal-project"},
		CreatedBy: automation.PersonCreator(), Workspace: t.TempDir(),
		Workstream: "personal-project", AnswersIn: automation.ScopeNotHere,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.QueueNow(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	conversation := "order-run-" + strconv.FormatInt(run.ID, 10)
	dir := filepath.Join(store.Root(), "runs", order.ID, strconv.FormatInt(run.ID, 10), conversation)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := session.SaveMeta(dir, session.Meta{ID: conversation, Title: order.Title, Workspace: dir, LastUserAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	const body = "Archived 2 newsletters. [[cause: mail:n1, mail:n2]]"
	at := time.Date(2026, 12, 2, 7, 0, 0, 0, time.UTC).Format(time.RFC3339)
	journal := fmt.Sprintf(`{"type":"message","role":"user","content":"Brief me","timestamp":%q}`+"\n", at)
	journal += fmt.Sprintf(`{"type":"message","role":"assistant","content":"","toolCalls":[{"id":"look","type":"function","function":{"name":"gmail_list_messages","arguments":"{\"ids\":[\"n1\"]}"}},{"id":"tidy","type":"function","function":{"name":"gmail_batch_modify","arguments":"{\"message_ids\":[\"n1\",\"n2\"]}"}}],"timestamp":%q}`+"\n", at)
	journal += fmt.Sprintf(`{"type":"message","role":"tool","toolCallId":"look","content":"2 messages","timestamp":%q}`+"\n", at)
	journal += fmt.Sprintf(`{"type":"message","role":"tool","toolCallId":"tidy","content":"archived","timestamp":%q}`+"\n", at)
	line, err := json.Marshal(map[string]string{"type": "message", "role": "assistant", "content": body, "timestamp": at})
	if err != nil {
		t.Fatal(err)
	}
	journal += string(line) + "\n"
	if err := os.WriteFile((session.Place{Dir: dir}).Transcript(), []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}
	run.Outcome, run.Line, run.Detail, run.Transcript = automation.OutcomeDone, "Morning brief", body, dir
	run.ConversationID = conversation
	if err := store.Finish(run); err != nil {
		t.Fatal(err)
	}
	raw, rpcErr := newActionWire(t, backend).call("orders.runs", map[string]string{"id": order.ID})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	var receipt struct {
		Runs []struct {
			Detail  string           `json:"detail"`
			Anchors []map[string]any `json:"anchors"`
			Results []map[string]any `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	if len(receipt.Runs) != 1 {
		t.Fatalf("runs = %s", raw)
	}
	got := receipt.Runs[0]
	if got.Detail != "Archived 2 newsletters." {
		t.Fatalf("detail = %q", got.Detail)
	}
	wantAnchors := []map[string]any{{"at": float64(23), "causes": []any{"mail:n1", "mail:n2"}}}
	if !reflect.DeepEqual(got.Anchors, wantAnchors) {
		t.Fatalf("anchors = %#v", got.Anchors)
	}
	if len(got.Results) != 1 || got.Results[0]["call"] != "tidy" || got.Results[0]["action"] != "gmail_batch_modify" ||
		!reflect.DeepEqual(got.Results[0]["causes"], []any{"mail:n1", "mail:n2"}) {
		t.Fatalf("results = %#v", got.Results)
	}
}
