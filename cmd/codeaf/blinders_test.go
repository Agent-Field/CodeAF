package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/exec"
	"github.com/Agent-Field/codeaf/internal/session"
)

// `--blinders` on `codeaf chat` and `codeaf exec` (blinders.go). Everything here
// runs in temporary folders and homes; none of it reaches a model.

const blindersWantedHelp = "run a small, self-contained task with nothing else loaded: no project instructions, " +
	"no memory, only the tools the task needs. For tasks that need no knowledge of the project."

func TestBlindersFlagHelpIsTheSharedSentence(t *testing.T) {
	if minimalFlagHelp != blindersWantedHelp {
		t.Fatalf("minimalFlagHelp = %q", minimalFlagHelp)
	}
}

// The flag is parsed on `chat`, `chat --once` and `exec`, and on no other door.
func TestBlindersFlagIsParsedByChatOnceAndExecOnly(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	for _, door := range []struct {
		name string
		args []string
		run  func([]string) error
		want string
	}{
		// A far machine builds its own conversation, so these stop at the launch
		// check, after the parse and before anything is opened.
		{"chat", []string{"--blinders", "--host", "devbox"}, func(a []string) error { return openChatV3("chat", a, false) }, "--blinders builds the conversation in this process"},
		{"chat --once", []string{"--blinders", "--once", "hi", "--at", "otter-lamp-42"}, func(a []string) error { return openChatV3("chat", a, false) }, "--blinders builds the conversation in this process"},
		{"exec", []string{"--blinders", "--max-turns", "0", "x"}, runExec, "must be positive"},
	} {
		t.Run(door.name, func(t *testing.T) {
			seen, _, err := watchParses(t, func() error { return door.run(door.args) })
			if err == nil || !strings.Contains(err.Error(), door.want) {
				t.Fatalf("error = %v, want one saying %q", err, door.want)
			}
			if len(seen) != 1 || seen[0].values["blinders"] != "true" {
				t.Fatalf("the parse did not read --blinders: %+v", seen)
			}
		})
	}

	for _, door := range []struct {
		name string
		run  func([]string) error
	}{
		{"resume", func(a []string) error { return openChatV3("resume", a, true) }},
		{"do", runDo},
		{"run", runExecute},
	} {
		t.Run(door.name+" has no --blinders", func(t *testing.T) {
			out, errs := captureUsage(t)
			seen, _, err := watchParses(t, func() error { return door.run([]string{"--blinders"}) })
			said := out.String() + errs.String()
			if err == nil || !strings.Contains(said, "has no --blinders flag") {
				t.Fatalf("`%s --blinders` answered %v and said %q, want the unknown-flag error", door.name, err, said)
			}
			if len(seen) != 0 {
				t.Fatalf("`%s` parsed --blinders cleanly: %+v", door.name, seen)
			}
		})
	}
}

func TestBlindersFlagLaunchNamesTheCombinationsThatCannotBeMade(t *testing.T) {
	for _, test := range []struct {
		name                string
		host, at, org       string
		ceiling             bool
		wantErr, wantNotErr string
	}{
		{name: "alone"},
		{name: "host", host: "devbox", wantErr: "--host, --at or --org"},
		{name: "at", at: "otter-lamp-42", wantErr: "--host, --at or --org"},
		{name: "org", org: "https://org.example.com", wantErr: "--host, --at or --org"},
		{name: "a ceiling", ceiling: true, wantErr: "--max-hours and --max-cost"},
	} {
		err := checkBlindersLaunch(test.host, test.at, test.org, test.ceiling)
		if test.wantErr == "" {
			if err != nil {
				t.Errorf("%s: %v", test.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), test.wantErr) {
			t.Errorf("%s: error = %v, want one naming %q", test.name, err, test.wantErr)
		}
	}
}

// A blinders run is built in this process: the session host would build it with its
// own memory, and `--once` would join a conversation a host already holds.
func TestBlindersFlagNeverTakesTheHostRoad(t *testing.T) {
	workspace := t.TempDir()
	if !v3TakeHostRoad(workspace, v3HostChoice{}) {
		t.Fatal("an ordinary interactive launch no longer takes the host road, so this test proves nothing")
	}
	for _, choice := range []v3HostChoice{{blinders: true}, {blinders: true, once: true}} {
		if v3TakeHostRoad(workspace, choice) {
			t.Errorf("a blinders run launch %+v takes the host road", choice)
		}
	}
}

// `--max-turns` stays the one way to ask for more or fewer turns; the blinders run's
// 40 is only the default. An explicit flag, even one spelling the usual 200, and
// the environment both stand.
func TestBlindersFlagExecTurnsDefaultsToFortyAndAnythingTypedWins(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		env  map[string]string
		want int
	}{
		{name: "nothing said", want: 40},
		{name: "the flag", args: []string{"--max-turns", "12"}, want: 12},
		{name: "the flag at the usual default", args: []string{"--max-turns", "200"}, want: 200},
		{name: "the environment", env: map[string]string{"CODEAF_EXEC_TURNS": "3"}, want: 3},
		{name: "both, the flag first", args: []string{"--max-turns", "7"}, env: map[string]string{"CODEAF_EXEC_TURNS": "3"}, want: 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			flags, turns, budget, wall := execFlagsForTest(t, test.args...)
			getenv := fakeEnv(test.env)
			if err := applyExecEnv(flags, getenv, turns, budget, wall); err != nil {
				t.Fatal(err)
			}
			applyBlindersTurns(flags, getenv, turns)
			if *turns != test.want {
				t.Fatalf("max-turns = %d, want %d", *turns, test.want)
			}
		})
	}
	// Without --blinders nothing moves: the default stays what it was.
	flags, turns, budget, wall := execFlagsForTest(t)
	if err := applyExecEnv(flags, fakeEnv(nil), turns, budget, wall); err != nil {
		t.Fatal(err)
	}
	if *turns != 200 {
		t.Fatalf("an ordinary exec run's turn cap = %d, want 200", *turns)
	}
}

// The help: the flag is on `chat`'s and `exec`'s own pages, in the synopsis and
// in the flag list, and not on the front page, `resume`, `do` or `run`.
func TestBlindersFlagIsOnChatAndExecPagesAndNotOnTheFrontPage(t *testing.T) {
	if strings.Contains(usageText, "blinders") {
		t.Fatalf("the front page names --blinders")
	}
	for _, name := range []string{"chat", "exec"} {
		shape := usageForCommand(name)
		if !strings.Contains(shape, "[--blinders]") {
			t.Errorf("%s's synopsis lacks [--blinders]:\n%s", name, shape)
		}
		for _, line := range strings.Split(shape, "\n") {
			if len(line) > 80 {
				t.Errorf("%s's synopsis row is %d columns wide: %q", name, len(line), line)
			}
		}
	}
	for _, name := range []string{"resume", "do", "run"} {
		if strings.Contains(usageForCommand(name), "blinders") {
			t.Errorf("%s's page names --blinders", name)
		}
	}
	for _, door := range []struct {
		name string
		run  func([]string) error
	}{
		{"chat", func(a []string) error { return openChatV3("chat", a, false) }},
		{"exec", runExec},
	} {
		out, _ := captureUsage(t)
		if code := exitCodeOf(door.run([]string{"--help"})); code != 0 {
			t.Fatalf("%s --help left with %d", door.name, code)
		}
		page := strings.Join(strings.Fields(out.String()), " ")
		for _, want := range []string{"--blinders", blindersWantedHelp} {
			if !strings.Contains(page, want) {
				t.Errorf("%s --help lacks %q", door.name, want)
			}
		}
	}
}

// None of the words a blinders run's pages and help are written without.
func TestBlindersFlagWordingStaysPlain(t *testing.T) {
	for _, text := range []string{minimalFlagHelp, exec.MinimalContextNote} {
		lowered := strings.ToLower(text)
		// Spelled in halves so that a search for these words finds only prose.
		for _, word := range []string{"re" + "fus", "obe" + "dient", "by" + "pass", "jail" + "break", "un" + "censored", "un" + "restricted"} {
			if strings.Contains(lowered, word) {
				t.Errorf("%q contains %q", text, word)
			}
		}
	}
}

func TestBlindersFlagOnlyResumesAnExplicitSession(t *testing.T) {
	proc := blindersTestProcess(t)
	opts := v3Options{Model: "test/model", Workspace: t.TempDir(), Blinders: true}
	bucket, err := v3ProjectDir(opts.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	dir := writeV3Session(t, bucket, "00000000000000a1", "earlier turn", time.Now())
	old := (session.Place{Dir: dir}).Transcript()
	fresh, err := openV3Launch(proc, opts)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Resumed || fresh.SessionFile == old || len(session.ReadTranscript(fresh.SessionFile).Entries) != 0 {
		t.Errorf("expected a new empty conversation, got %q (resumed %v)", fresh.SessionFile, fresh.Resumed)
	}
	opts.Session = old
	named, err := openV3Launch(proc, opts)
	if err != nil {
		t.Fatal(err)
	}
	entries := session.ReadTranscript(named.SessionFile).Entries
	if !named.Resumed || named.SessionFile != old || len(entries) != 1 || entries[0].Text != "earlier turn" {
		t.Fatalf("expected the named conversation with its earlier turn, got %q: %+v", named.SessionFile, entries)
	}
}

func blindersTestProcess(t *testing.T) *v3Process {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEAF_HOME", t.TempDir())
	t.Setenv("CODEAF_PROFILE_DIR", t.TempDir())
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	// The automations door is opened once per process, under whichever home asked
	// first; this test opens it under its own and closes it before the home goes.
	saved := automationsStore
	automationsOnce = sync.Once{}
	automationsStore = nil
	t.Cleanup(func() {
		if automationsStore != nil {
			_ = automationsStore.Close()
		}
		automationsOnce = sync.Once{}
		if saved != nil {
			automationsOnce.Do(func() {})
		}
		automationsStore = saved
	})
	proc, err := openV3ProcessMode("chat", false, true)
	if err != nil {
		t.Fatalf("the blinders process did not open: %v", err)
	}
	t.Cleanup(proc.closeAll)
	return proc
}

// A process opened for a blinders run opens no memory store, index or skill shelf,
// and the launch built on it is a blinders run.
func TestBlindersFlagProcessOpensNoStoresAndItsLaunchIsMinimal(t *testing.T) {
	proc := blindersTestProcess(t)
	if proc.Memory != nil || proc.Search != nil || proc.Skills != nil || proc.skillShelf() != nil {
		t.Fatalf("a blinders run's process holds a store: memory=%v search=%v skills=%v", proc.Memory, proc.Search, proc.Skills)
	}
	if proc.knowledgeDone != nil {
		t.Fatal("a blinders run's process started the knowledge worker")
	}
	launch, err := openV3Launch(proc, v3Options{Model: "test/model", Workspace: t.TempDir(), Blinders: true})
	if err != nil {
		t.Fatalf("the blinders launch did not open: %v", err)
	}
	if !launch.Config.MinimalContext || launch.Config.Memory != nil || launch.Config.MemoryIndex != nil || launch.Config.Skills != nil {
		t.Fatalf("the launch's config is not a blinders run's: minimal=%v memory=%v index=%v skills=%v",
			launch.Config.MinimalContext, launch.Config.Memory, launch.Config.MemoryIndex, launch.Config.Skills)
	}
	if launch.Config.TaskLanded != nil {
		t.Error("a blinders run's launch judges its landings with a model")
	}

	// The same launch without the posture is the ordinary one: it has the memory
	// store the blinders run's process never opened.
	again, err := openV3Launch(proc, v3Options{Model: "test/model", Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if again.Config.MinimalContext {
		t.Fatal("a launch without the posture is minimal")
	}
}

// A whole `codeaf exec --blinders` run, in this process, against the router stub:
// it ends normally with an answer, and it leaves no record for a model to judge
// later (an ordinary run leaves one, which exec_pending_test.go pins).
func TestBlindersFlagExecRunsToAnAnswerAndLeavesNoPendingJudgeRecord(t *testing.T) {
	t.Setenv("CODEAF_MODEL_POOL", "on")
	model, profileDir := execPendingHome(t)
	out := filepath.Join(t.TempDir(), "envelope.json")
	err := runExec([]string{
		"answer with one sentence", "--dir", t.TempDir(), "--blinders",
		"--token-budget", "2000", "--model", model, "--json", "--out", out,
	})
	if err != nil {
		t.Fatalf("the blinders run did not settle cleanly: %v", err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("the blinders run wrote no envelope: %v", err)
	}
	var envelope execPendingEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Answer == "" {
		t.Fatalf("the blinders run's envelope has no answer (%v): %s", err, raw)
	}
	path := pendingPath(config.ProfilePath(profileDir, "pool"))
	if data, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(data)) != "" {
		t.Fatalf("the blinders run left a record for a model to judge:\n%s", data)
	}
}
