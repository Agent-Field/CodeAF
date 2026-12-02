package tui3

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/plandb"
	"github.com/Agent-Field/codeaf/internal/session"
)

// THE RAIL NAMES A RUNNING SCRIPT AS A SCRIPT, from the tool the live step
// names, as the task page does (planroom.go), and never as a bash command whose
// text is the script's arguments.
func TestThePlanRailDrawsARunningScriptAsAScript(t *testing.T) {
	want, _ := toolWords(session.ScriptToolName, "")
	row := session.PlanTaskRow{ID: "t-3", Title: "Count pages", Status: "running", Live: plandb.LiveStep{
		Step: 2, Tool: session.ScriptToolName, Command: `{"source":"return 1"}`, Since: time.Now(),
	}}
	node := planRailNode(row)
	if !strings.HasPrefix(node.tool, want) || strings.Contains(node.tool, "source") {
		t.Errorf("the rail's call reads %q; want it to start %q and not show the script's arguments", node.tool, want)
	}
	row.Live = plandb.LiveStep{Step: 2, Command: "go test ./...", Since: time.Now()}
	if node := planRailNode(row); !strings.Contains(node.tool, "go test") {
		t.Errorf("a bash step's rail call reads %q; want the command", node.tool)
	}
}

// THE ERRAND PANE DRAWS A SCRIPT AS ONE ROW, as the chat and the app do: its
// calls are not rows of their own and do not close the reply in progress.
func TestTheErrandPaneDrawsAScriptAsOneRow(t *testing.T) {
	a := askMarkdownLab(t)
	ex := theExchange(a)
	if ex == nil {
		t.Fatal("asking from home made no exchange")
	}
	ex.startTurn(a.now())
	before := len(ex.rows)
	a.errandEvent(ex, session.Event{Kind: session.EventToolBegin, Tool: session.ScriptToolName, CallID: "s"})
	for _, id := range []string{"s-script-1", "s-script-2", "s-script-3"} {
		a.errandEvent(ex, session.Event{Kind: session.EventToolBegin, Tool: "web_fetch", CallID: id, Parent: "s"})
		a.errandEvent(ex, session.Event{Kind: session.EventToolEnd, Tool: "web_fetch", CallID: id, Parent: "s"})
	}
	a.errandEvent(ex, session.Event{Kind: session.EventToolEnd, Tool: session.ScriptToolName, CallID: "s"})
	tools := 0
	for _, row := range ex.rows[before:] {
		if row.kind == exchangeTool {
			tools++
		}
	}
	if tools != 1 {
		t.Errorf("the pane drew %d tool rows for one script; want 1", tools)
	}
}
