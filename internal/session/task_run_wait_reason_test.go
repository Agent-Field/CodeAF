package session

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/config"
)

// A HELD TASK SAYS WHY IT WAITS, WHERE A PERSON READS IT. The machine gate
// holding a run is a genuine hold and stays one; what was missing is the
// reason. The app's task row carries it in words that name the ceiling and the
// setting that moves it, and the saved run row keeps it, so a task that sat
// queued for minutes is never a silent "queued".
func TestAHeldRunSaysWhyItWaitsOnItsAppRowAndItsSavedRow(t *testing.T) {
	littleMemoryHost(t)
	t.Setenv("CODEAF_TASK_BELT", "bash")
	double := newBeltRunDouble("done")
	registerBeltRunEngine(t, double)
	dir := t.TempDir()
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(cfg *Config) {
		cfg.Workspace = newTestRepo(t)
		cfg.Place = Place{Dir: dir}
		cfg.SessionFile = filepath.Join(dir, placeTranscript)
		cfg.AskConsent = false
		cfg.TaskMaxLoad = 0
		cfg.TaskMinFreeMB = 1 << 40
	})
	id, _, _, err := agent.StartTask(context.Background(), "Write verified.txt with W04 verified.", false)
	if err != nil {
		t.Fatal(err)
	}
	beltRunWaitFor(t, "the held belt row", func() bool {
		rows := agent.graph().runRows(id)
		return len(rows) == 1 && rows[0].State == TaskQueued && rows[0].Waiting == waitingMachineBusy
	})
	view, found, err := agent.AppTask(strconv.FormatUint(id, 10))
	if err != nil || !found {
		t.Fatalf("AppTask = %v %v", found, err)
	}
	if !strings.Contains(view.Waiting, "free memory") || !strings.Contains(view.Waiting, config.KeyTaskMinFreeMB) {
		t.Fatalf("the app row waits for %q, want the free-memory reason naming %s", view.Waiting, config.KeyTaskMinFreeMB)
	}
	saved, err := os.ReadFile(filepath.Join(dir, placeTasks))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), view.Waiting) {
		t.Fatalf("the saved run row has no wait reason: %s", saved)
	}
	if _, err := agent.Cancel(CancelTask + ":" + strconv.FormatUint(id, 10)); err != nil {
		t.Fatal(err)
	}
	beltRunWaitFor(t, "the stopped held run", func() bool {
		agent.beltMu.Lock()
		defer agent.beltMu.Unlock()
		return agent.beltRun == nil
	})
	if view, _, _ := agent.AppTask(strconv.FormatUint(id, 10)); view.Waiting != "" {
		t.Fatalf("a stopped task still waits: %q", view.Waiting)
	}
}
