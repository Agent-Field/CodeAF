package main

// Review round 6's engine findings on this side of the seam: the hook every
// v3 door carries, idle release and a queued task, a start the person's
// change of manager overtook, and a conversation read by its id.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// EVERY V3 DOOR READS THE APP'S MARKS for its crew: --no-host, --once, the
// seam and the engine all build their config in v3ConfigFor.
func TestEveryV3DoorReadsTheAppsMarksForItsCrew(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEAF_HOME", t.TempDir())
	t.Setenv("CODEAF_MODEL", "deepseek/deepseek-v4.1-flash")
	t.Setenv("CODEAF_MODEL_POOL", "off")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-v1-test-fixture")
	dir := t.TempDir()
	proc := &v3Process{Settings: config.Config{ProfileDir: dir, Model: "deepseek/deepseek-v4.1-flash"}}
	for _, opts := range []v3Options{{Interactive: true}, {}} {
		cfg, _, _, err := v3ConfigFor(proc, opts, t.TempDir(), session.Place{}, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.ReachesComputer == nil {
			t.Errorf("a v3 conversation opened with %+v cannot read its crew's marks", opts)
		}
	}
}

// A TASK QUEUED WITH NOTHING TO WAIT ON is about to start: idle release does
// not strand it.
func TestIdleReleaseCountsAQueuedTaskAsMoving(t *testing.T) {
	if !appTasksMove([]session.AppTaskView{{ID: "1", State: "waiting", Queued: true}}) {
		t.Error("a queued task with nothing to wait on does not count as moving")
	}
	if appTasksMove([]session.AppTaskView{{ID: "1", State: "waiting"}}) {
		t.Error("a task waiting on nothing at all counts as moving")
	}
}

// A START THE PERSON'S CHANGE OF MANAGER OVERTOOK is not carried out: the
// member would take the new manager's marks with the old one's brief.
func TestACrewStartWrittenByAManagerNoLongerInChargeIsNotCarriedOut(t *testing.T) {
	const web = "/state/v3/places/proj/b0b0b0b0/transcript.jsonl"
	act := func(t *testing.T, swap bool) bool {
		t.Helper()
		backend, _, _, id := crewBackend(t)
		setManager := func(key string) {
			t.Helper()
			if err := teamstore.Update(backend.profileDir, func(f *teamstore.File) error { return f.SetManager(id, key) }); err != nil {
				t.Fatal(err)
			}
		}
		writer := appFakeTranscript
		if swap {
			// @web managed the crew when it wrote the start; the person then
			// handed the crew to the conversation the app holds.
			writer = web
			setManager(web)
		}
		sid, err := teamstore.AppendTrafficID(backend.profileDir, id, teamstore.Entry{Kind: teamstore.KindStart, From: teamstore.FromManager, To: "newbie", Text: "Own the export."})
		if err != nil {
			t.Fatal(err)
		}
		if swap {
			setManager(appFakeTranscript)
		}
		e, ok, err := teamstore.ReadEntry(backend.profileDir, id, sid)
		if err != nil || !ok {
			t.Fatalf("start line: %v %v", ok, err)
		}
		if e.FromKey != writer {
			t.Fatalf("the log stamped the start's writer as %q, want %q", e.FromKey, writer)
		}
		file, err := teamstore.Load(backend.profileDir)
		if err != nil {
			t.Fatal(err)
		}
		team, _ := file.Team(id)
		backend.crewAct(backend.crews(), appCrewRead{file: file}, team, e)
		after, err := teamstore.Load(backend.profileDir)
		if err != nil {
			t.Fatal(err)
		}
		again, _ := after.Team(id)
		for _, claimed := range again.Starts {
			if claimed == sid {
				return true
			}
		}
		return false
	}
	if !act(t, false) {
		t.Fatal("a start by the crew's manager was not carried out")
	}
	if act(t, true) {
		t.Error("a start the person's change of manager overtook was carried out with the new manager's marks")
	}
}

// A CONVERSATION NAMED ONLY BY ITS ID is read by its own marks: with no app
// here, by the app's state file.
func TestAConversationNamedByItsIDIsReadByItsOwnMarks(t *testing.T) {
	previous := appClientToolsBackend.Swap(nil)
	t.Cleanup(func() { appClientToolsBackend.Store(previous) })
	t.Setenv(home.EnvVar, t.TempDir())
	if err := os.MkdirAll(filepath.Dir(appStatePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appStatePath(), []byte(`{"off_computer":{"kept0001":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if reaches, err := appReachesComputer(teamstore.Member{Key: "plain0001"}); !reaches || err != nil {
		t.Errorf("an unmarked conversation by id reaches %v (%v)", reaches, err)
	}
	if reaches, err := appReachesComputer(teamstore.Member{Key: "kept0001"}); reaches && err == nil {
		t.Error("a kept conversation by id is said to reach this computer")
	}
}
