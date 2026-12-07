package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestMorningBriefReceiptReturnsFullAnswerAndOpensItsOwnJournal(t *testing.T) {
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
	if err := session.SaveMeta(dir, session.Meta{
		ID: conversation, Title: order.Title, Workspace: dir, LastUserAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	const body = "Morning brief\nFinished: Publish the cobalt release."
	record, err := json.Marshal(map[string]string{"type": "message", "role": "assistant", "content": body})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile((session.Place{Dir: dir}).Transcript(), append(record, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	run.Outcome, run.Line, run.Detail, run.Transcript = automation.OutcomeDone, "Morning brief", body, dir
	run.ConversationID = conversation
	if err := store.Finish(run); err != nil {
		t.Fatal(err)
	}
	wire := newActionWire(t, backend)
	raw, rpcErr := wire.call("orders.runs", map[string]string{"id": order.ID})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	var receipt struct {
		Runs []struct {
			Detail         string `json:"detail"`
			ConversationID string `json:"conversation_id"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	if len(receipt.Runs) != 1 || receipt.Runs[0].Detail != body || receipt.Runs[0].ConversationID != conversation {
		t.Fatalf("run receipt = %s, want full body and conversation %q", raw, conversation)
	}
	raw, rpcErr = wire.call("agents.open", map[string]string{"id": conversation})
	if rpcErr != nil || !strings.Contains(string(raw), conversation) {
		t.Fatalf("opening the run conversation: %s, %v", raw, rpcErr)
	}
	raw, rpcErr = wire.call("agents.entries", map[string]string{"id": conversation})
	if rpcErr != nil || !strings.Contains(string(raw), "Finished: Publish the cobalt release.") {
		t.Fatalf("reading the opened conversation: %s, %v", raw, rpcErr)
	}
	if _, err := backend.find(conversation); err == nil {
		t.Fatal("the read-only order conversation entered the normal agent lookup")
	}
	run.Transcript = t.TempDir()
	if err := store.Finish(run); err != nil {
		t.Fatal(err)
	}
	if _, rpcErr := wire.call("agents.entries", map[string]string{"id": conversation}); rpcErr == nil {
		t.Fatal("a run receipt can redirect reads outside its own folder")
	}
}
