package tui3

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/session"
)

// A SCRIPT'S CALL IS DRAWN UNDER ITS SCRIPT LIVE, as it is on the plan page:
// the event's parent is the fact, and the row carries it.
func TestFeedDrawsAScriptsCallNested(t *testing.T) {
	f := &feed{live: -1, think: -1}
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "script", CallID: "s"})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "s-script-1", Parent: "s"})
	f.ingest(session.Event{Kind: session.EventToolEnd, Tool: "bash", CallID: "s-script-1", Parent: "s"})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "s-script-2", Parent: "s"})
	f.ingest(session.Event{Kind: session.EventToolFailed, Tool: "bash", CallID: "s-script-2", Parent: "s", Output: "boom"})
	var script, nested int
	for _, e := range f.entries {
		if e.kind != entryTool {
			continue
		}
		if e.nested {
			nested++
		} else {
			script++
		}
	}
	if script != 1 || nested != 2 {
		t.Errorf("rows: %d top-level, %d nested; want 1 and 2", script, nested)
	}
}

// A SCRIPT'S OWN CALL ENDING IS NOT THE BATCH ENDING. The script is still
// running, so no request is out and the wait for the model must not start;
// the script's own end starts it.
func TestAScriptsOwnCallEndingDoesNotStartTheWaitForTheModel(t *testing.T) {
	a := newWaitingApp(t, 0)
	a.awaited = time.Time{}
	drive(t, a, streamEventMsg{gen: a.gen, ev: session.Event{Kind: session.EventToolEnd, Tool: "bash", CallID: "s-script-1", Parent: "s"}})
	if !a.awaited.IsZero() {
		t.Fatal("a script's own call ending started the wait for the model while the script still ran")
	}
	drive(t, a, streamEventMsg{gen: a.gen, ev: session.Event{Kind: session.EventToolEnd, Tool: "script", CallID: "s"}})
	if a.awaited.IsZero() {
		t.Fatal("the script's own end did not start the wait for the model")
	}
}

// A SCRIPT'S CALLS HANG UNDER THE SCRIPT, NOT UNDER THE ROW ABOVE THEM. When
// the model batches a script with another call, both rows begin first; the
// script's calls then go straight after the script, as a reopened
// conversation draws them.
func TestFeedHangsAScriptsCallsUnderTheScriptInABatch(t *testing.T) {
	f := &feed{live: -1, think: -1}
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "script", CallID: "s"})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "read", CallID: "r"})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "s-script-1", Parent: "s"})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "s-script-2", Parent: "s"})
	var order []string
	for _, e := range f.entries {
		if e.kind == entryTool {
			order = append(order, e.callID)
		}
	}
	want := []string{"s", "s-script-1", "s-script-2", "r"}
	if strings.Join(order, " ") != strings.Join(want, " ") {
		t.Errorf("rows = %v, want %v", order, want)
	}
}

// A NESTED CALL'S END NEVER CLOSES A ROW THAT IS NOT ITS OWN. A surface that
// missed the nested begin still gets the end; it must not take the oldest
// running bash, which here is the model's own `go test`, and the failure it
// reports is drawn under its script rather than at the bottom.
func TestANestedEndWithNoRowLeavesTheModelsOwnCallRunning(t *testing.T) {
	f := &feed{live: -1, think: -1}
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "b", Args: `{"command":"go test ./..."}`})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "script", CallID: "s"})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "read", CallID: "r"})
	f.ingest(session.Event{Kind: session.EventToolFailed, Tool: "bash", CallID: "s-script-1", Parent: "s", Args: `{"command":"ls"}`, Output: "boom"})
	var order []string
	for _, e := range f.entries {
		if e.kind != entryTool {
			continue
		}
		order = append(order, e.callID+":"+map[bool]string{true: "live", false: "closed"}[e.status.live()])
		if e.callID == "b" && !e.status.live() {
			t.Errorf("the model's own bash was closed by a script's call: %+v", e.detail)
		}
	}
	if len(f.entries) < 4 || !f.entries[2].nested {
		t.Errorf("rows = %v; want the script's failed call drawn straight under the script", order)
	}
}

// AND AN END WITH ITS OWN ID TAKES ITS OWN ROW, whatever the arguments say.
func TestAnEndTakesTheRowWithItsCallID(t *testing.T) {
	f := &feed{live: -1, think: -1}
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "b", Args: `{"command":"go test ./..."}`})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "script", CallID: "s"})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "s-script-1", Parent: "s", Args: `{"command":"ls -la"}`})
	f.ingest(session.Event{Kind: session.EventToolEnd, Tool: "bash", CallID: "s-script-1", Parent: "s", Args: `{"command":"ls…"}`, Output: "ok"})
	for _, e := range f.entries {
		if e.kind != entryTool {
			continue
		}
		if live := e.status.live(); (e.callID == "s-script-1") == live {
			t.Errorf("row %s live=%v after the nested call ended", e.callID, live)
		}
	}
}

// A ROW DRAWN ABOVE KEEPS WHAT THE PERSON SELECTED. A script's calls are
// inserted mid-transcript; the selection follows its own row down.
func TestAScriptsCallsDoNotMoveTheSelection(t *testing.T) {
	a := newWaitingApp(t, 0)
	send := func(ev session.Event) { drive(t, a, streamEventMsg{gen: a.gen, ev: ev}) }
	send(session.Event{Kind: session.EventToolBegin, Tool: "script", CallID: "s"})
	send(session.Event{Kind: session.EventToolBegin, Tool: "read", CallID: "r", Args: `{"path":"go.mod"}`})
	at := -1
	for i, e := range a.entries {
		if e.kind == entryTool && e.callID == "r" {
			at = i
		}
	}
	if at < 0 {
		t.Fatal("no read row")
	}
	a.sel = at
	a.capOpen[at] = true
	a.expand = expand{open: true, entry: at}
	send(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "s-script-1", Parent: "s"})
	send(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "s-script-2", Parent: "s"})
	if a.sel < 0 || a.sel >= len(a.entries) || a.entries[a.sel].callID != "r" {
		t.Fatalf("the selection moved off the read row to %d", a.sel)
	}
	if !a.capOpen[a.sel] || a.capOpen[at] {
		t.Errorf("the caption expansion did not follow its row: %v", a.capOpen)
	}
	if a.expand.entry != a.sel {
		t.Errorf("the open sheet names entry %d; want %d", a.expand.entry, a.sel)
	}
}

// AND THE PERSON'S UNCONFIRMED LINE FOLLOWS ITS OWN ROW. A steer typed while a
// script runs is echoed at the end; the script's next call is drawn above it,
// and the engine's answer must still settle that line.
func TestAScriptsCallsDoNotStrandAnEchoedLine(t *testing.T) {
	a := newWaitingApp(t, 0)
	a.host = "devbox"
	send := func(ev session.Event) { drive(t, a, streamEventMsg{gen: a.gen, ev: ev}) }
	send(session.Event{Kind: session.EventToolBegin, Tool: "script", CallID: "s"})
	a.entries = append(a.entries, entry{kind: entryUser, text: "also check the docs"})
	token := a.echoPending()
	if token == 0 {
		t.Fatal("the line was not echoed")
	}
	send(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "s-script-1", Parent: "s"})
	a.echoConfirmed(token)
	for _, e := range a.entries {
		if e.kind == entryUser && e.pending {
			t.Fatal("the echoed line stayed pending after the engine took it")
		}
	}
}

// A SCRIPT'S CALL NEVER TAKES A ROW THE MODEL ANNOUNCED. The model's own bash
// is queued beside the script; the script's bash begins first and is drawn
// under its script, leaving the queued row for the call it belongs to.
func TestAScriptsBeginDoesNotTakeTheModelsAnnouncedRow(t *testing.T) {
	f := &feed{live: -1, think: -1}
	f.ingest(session.Event{Kind: session.EventToolAnnounced, Tool: "script", CallID: "s"})
	f.ingest(session.Event{Kind: session.EventToolAnnounced, Tool: "bash", CallID: "b", Args: `{"command":"ls"}`})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "script", CallID: "s"})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "bash", CallID: "s-script-1", Parent: "s", Args: `{"command":"ls"}`})
	var model, nested int
	for _, e := range f.entries {
		if e.kind != entryTool || e.tool != "bash" {
			continue
		}
		switch {
		case e.nested && e.callID == "s-script-1":
			nested++
		case !e.nested && e.status == toolQueued:
			model++
		}
	}
	if model != 1 || nested != 1 {
		t.Errorf("bash rows: %d queued for the model, %d nested; want 1 and 1", model, nested)
	}
}

// A SCRIPT'S CALL NEVER TIMES THE MODEL'S OWN ROW. A surface that missed the
// nested begin has no row with the call's id, and a row with no call id is
// matched by name; the model's bash is not the script's bash.
func TestAScriptsFinishDoesNotTimeTheModelsRow(t *testing.T) {
	f := &feed{live: -1, think: -1}
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "bash", Args: `{"command":"go test ./..."}`})
	f.ingest(session.Event{Kind: session.EventToolBegin, Tool: "script", CallID: "s"})
	f.ingest(session.Event{Kind: session.EventToolFinished, Tool: "bash", CallID: "s-script-1", Parent: "s", Args: `{"command":"ls…"}`, Took: 3 * time.Second})
	for _, e := range f.entries {
		if e.kind == entryTool && e.tool == "bash" && !e.nested && e.ran > 0 {
			t.Errorf("the model's own bash took the script call's time: %v", e.ran)
		}
	}
}
