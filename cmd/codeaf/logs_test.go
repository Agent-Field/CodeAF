package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/cellstore"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/calllog"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/testutil"
)

// TestMain switches the model-call log OFF for this package and gives the
// binary a machine of its own to run on.
//
// The log is always on in the product, so a test binary that says nothing about
// it appends a row for every call these tests make — including the ones that
// deliberately dial a host that does not exist — into the developer's own
// ~/.codeaf/logs/calls.jsonl, where it is noise in the one file somebody is
// reading to debug a real run. The tests below read fixtures instead.
//
// AND THE SAME ARGUMENT IS TRUE OF THE CREDENTIALS AND THE STATE ROOT, which is
// what [isolateTestEnvironment] answers: several doors here are driven end to
// end in the belief that they stop at a missing key, and on a developer's laptop
// they stopped at a live provider instead (testenv_test.go carries the whole
// case).
func TestMain(m *testing.M) {
	// A child this suite started leaves with its parent ([startOwnedChild]).
	leaveWithTestParent()
	// Loopback fixtures stand in for hosted providers, including their retry policy.
	if _, pinned := os.LookupEnv(config.EnvResponsePatience); !pinned {
		os.Setenv(config.EnvResponsePatience, "1")
	}
	// THE RUNNER BASE IS ONE FIXED FOLDER PER USER, SHARED BY EVERY TEST PROCESS
	// AND NEVER THE LIVE ONE. It is short, so Unix sockets fit under macOS's long
	// TMPDIR, and it is never /tmp/codeaf-runners-<uid>, so no test reaches a
	// runner a person is using. It is fixed rather than made per process because
	// helper children re-run this binary with an environment of their own, and
	// some are killed or leave through os.Exit before they could remove a folder
	// of their own: a per-process folder piled up one empty directory per
	// helper. Socket names inside are hashes of each test's own state root, so
	// concurrent runs do not meet. Windows keeps a per-process folder under its
	// temporary directory, where the path limit is not a concern.
	runnerRuntime, ownRunnerRuntime := filepath.Join("/tmp", fmt.Sprintf("codeaf-test-%d", os.Getuid())), false
	if runtime.GOOS == "windows" {
		created, err := os.MkdirTemp(os.TempDir(), "rt")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		runnerRuntime, ownRunnerRuntime = created, true
	} else if err := os.MkdirAll(runnerRuntime, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	removeRunnerRuntime := func() {
		if ownRunnerRuntime {
			_ = os.RemoveAll(runnerRuntime)
		}
	}
	factoryRunnerRuntimeDefault = runnerRuntime
	// Inherited overrides must not send a test or its child to a live runner.
	env.ConsumeExact(factoryRunnerRuntimeEnv)
	// A SHELL RUN'S CHILD COMES IN HERE: carried_test.go starts this very test
	// binary as the program's process, marked in its environment, and the
	// binary then runs the dispatch the way `codeaf <name>` would. Its
	// environment is the parent's, already isolated below.
	if code, child := runAsCarriedChild(); child {
		removeRunnerRuntime()
		os.Exit(code)
	}
	// AND IT IS NOT CODEAF. Started with a subcommand (`suite clock`, as the
	// clock starter once started it under a name not ending in .test), a test
	// binary ignores it and runs its whole suite with no deadline, which opens
	// windows that start more of it. Every helper this suite starts names a
	// test first (-test.run=...), so a first argument that is not a flag is
	// never this suite's own, and the binary leaves.
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintf(os.Stderr, "this is cmd/codeaf's test binary, not codeaf: it does not run %q\n", os.Args[1])
		removeRunnerRuntime()
		os.Exit(2)
	}
	if err := testutil.CanonicalizeTempRoots(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		removeRunnerRuntime()
		os.Exit(1)
	}
	// C27.7 keeps unrelated CLI fixtures on host execution. Cell wiring tests
	// declare availability, and engine-backed tests require the real engine;
	// the stamped binary smoke independently proves the production default.
	restoreCells := cell.UseAvailabilityInTests(false)
	if _, pinned := os.LookupEnv(calllog.EnvVar); !pinned {
		os.Setenv(calllog.EnvVar, calllog.OffValue)
	}
	// AND THE POOL'S SUBMIT ADDRESS IS PINNED, to a machine that does not
	// answer, unless this process was deliberately started with one. The
	// resolver holds the relay's own address when nothing says otherwise, so a
	// test that records pool rows and pins no destination of its own hands
	// them — the judge's scores of a fixture, under an install's own nonce —
	// to the public pool, which is exactly what the sweep tests did before
	// their pins. Rows a test built never reach the pool; t.Setenv still wins
	// for a test that means it, and pool_guard_test.go is the proof the floor
	// holds for the one that forgets.
	if _, pinned := os.LookupEnv("CODEAF_MODEL_POOL_SUBMIT_URL"); !pinned {
		os.Setenv("CODEAF_MODEL_POOL_SUBMIT_URL", "http://127.0.0.1:1/v1/rows")
	}
	// Ordinary doctor tests have fake keys and must never contact a provider.
	doctorKeyClient = &http.Client{Transport: setupHealthTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline test fixture") })}
	readinessLookPath = func(string) (string, error) { return "", errors.New("tools absent in test fixture") }
	// No test asks the developer's own gh who it is signed in as (connect_github.go).
	ghLoginAsk = func(context.Context) (string, error) { return "", nil }
	restore := isolateTestEnvironment()
	// AND THE CREW ROUTER READS ONE FIXED CATALOG. The process's catalog is
	// seated once, by whichever test first builds it, from whatever server that
	// test stood up — so every later door would route its unpinned seats against
	// a stranger's rows, or none. Two priced, tool-serving rows make routing
	// deterministic for the whole binary; seatCrewCatalog still overrides it for
	// a test that means a catalog of its own.
	config.CrewCatalog = func() []catalog.Model { return crewDoorCatalog() }
	seatCrewRows = func(func() []catalog.Model) {}
	// AND THE TELEMETRY OFF SWITCH IS CLEARED, because since the pool learned
	// to hear it (config.ModelPoolResolved) a shell that exports it quiets the
	// pool to `read`, and every pool test here that means the default would
	// read a mode the shell chose. Clearing it sends nothing anywhere: a test
	// binary never reports (internal/telemetry's underGoTest), and the pool's
	// submit address is pinned above. A test that means the switch sets it.
	os.Unsetenv("CODEAF_TELEMETRY")
	os.Unsetenv("DO_NOT_TRACK")
	// AND THIS BINARY'S SUITE IS THE OLDER BELT'S SUITE, for the reason
	// internal/session's TestMain gives at length: these tests drive `codeaf do`
	// and the task doors down the node road they were written against, and they
	// said which road by saying nothing. The pin is unconditional and it is set
	// AFTER the isolation above, which clears this variable when the binary was
	// launched by a plan worker — a suite whose answer depends on what the
	// person running it exported is the one thing a test may not be, and a pin
	// that a later unset undoes is not a pin. A test that means the harness sets
	// "bash" for itself and wins.
	os.Setenv("CODEAF_TASK_BELT", "node")
	code := m.Run()
	cellstore.StopSpawned() // no engine daemon outlives the run
	restoreCells()
	restore()
	removeRunnerRuntime()
	os.Exit(code)
}

// fixtureRows is the log a person could actually have, as it sits on disk: a
// refused attempt that taught the adapter something, the retry that landed —
// carrying the whole of what the row holds, the lane asked for and the lane
// that served, the wait before the first token, the moment the watch was
// holding and the hedge that was fired against it — and one call that went out
// and has not come back. The first two belong to a run; the third carries no
// run at all, which is what almost every row on disk looks like today and is
// the case --run has to be honest about.
func fixtureRows() []string {
	return []string{
		`{"ts":"2026-08-28T21:12:41.000Z","id":"aaaaaaaa","phase":"start","run":"r-7f3a","tag":"compile","model":"z-ai/glm-5.3-flash","lane":"deepinfra","effort":"low","max_tokens":10240,"messages":2,"attempt":1}`,
		`{"ts":"2026-08-28T21:12:41.200Z","id":"aaaaaaaa","run":"r-7f3a","tag":"compile","model":"z-ai/glm-5.3-flash","lane":"deepinfra","served":"deepinfra","effort":"low","max_tokens":10240,"messages":2,"attempt":1,"status":400,"ms":200,"error":"Reasoning is mandatory for this endpoint","learned":["reasoning_mandatory"]}`,
		`{"ts":"2026-08-28T21:12:41.300Z","id":"bbbbbbbb","phase":"start","run":"r-7f3a","tag":"compile","model":"z-ai/glm-5.3-flash","effort":"low","max_tokens":10240,"messages":2,"attempt":2}`,
		`{"ts":"2026-08-28T21:12:53.000Z","id":"bbbbbbbb","run":"r-7f3a","tag":"compile","model":"z-ai/glm-5.3-flash","lane":"auto","served":"coreweave","effort":"low","max_tokens":10240,"messages":2,"stream":true,"attempt":2,"status":200,"ms":12700,"ttft_ms":420,"hazard_ceiling_ms":8000,"action":"hedge","arms":2,"hedged":true,"waste_usd":0.0012,"finish":"stop","prompt_tokens":1204,"completion_tokens":466,"cached_tokens":1024,"cost":0.0003}`,
		`{"ts":"2026-08-28T21:13:04.000Z","id":"cccccccc","phase":"start","tag":"leaf","node":"build","model":"z-ai/glm-5.3","lane":"novita","effort":"high","max_tokens":65536,"hazard_ceiling_ms":30000,"messages":9,"tools":11,"attempt":1}`,
	}
}

// fixtureLog writes those rows where the reader will find them.
func fixtureLog(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "calls.jsonl")
	lines := strings.Join(fixtureRows(), "\n") + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// stoppedClock is a fixed now, so an in-flight call's age is a fact rather than
// a race against the test runner.
func stoppedClock(t *testing.T) func() time.Time {
	t.Helper()
	moment, err := time.Parse(time.RFC3339, "2026-08-28T21:16:16Z")
	if err != nil {
		t.Fatal(err)
	}
	return func() time.Time { return moment }
}

func TestLogsRendersTheLastCallsOnePerLine(t *testing.T) {
	var out strings.Builder
	if err := runLogsWith([]string{"--tail", "2"}, &out, fixtureLog(t), stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	// The calls and NOTHING ELSE. Where the log is is commentary and goes to
	// the aside (streams.go); stdout is the rows a script counts.
	if len(lines) != 2 {
		t.Fatalf("--tail 2 should print two calls and nothing else; got %d lines:\n%s", len(lines), out.String())
	}
	if strings.HasSuffix(lines[0], "calls.jsonl") {
		t.Errorf("the path is back on stdout, in front of the rows: %q", lines[0])
	}
	answered, inFlight := lines[0], lines[1]
	for _, want := range []string{"21:12:53", "compile", "z-ai/glm-5.3-flash", "low", "max 10240",
		"→ 200", "12.7s", "stop", "1204 in", "466 out", "1024 cached", "$0.0003"} {
		if !strings.Contains(answered, want) {
			t.Errorf("the answered call's line is missing %q: %q", want, answered)
		}
	}
	// A call that went out and has not come back is the line this command
	// exists for.
	for _, want := range []string{"leaf", "#build", "max 65536", "⋯ in flight", "3m12s"} {
		if !strings.Contains(inFlight, want) {
			t.Errorf("the in-flight call's line is missing %q: %q", want, inFlight)
		}
	}
}

func TestLogsShowsARefusalAndWhatItTaught(t *testing.T) {
	var out strings.Builder
	if err := runLogsWith([]string{"--tail", "3"}, &out, fixtureLog(t), stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	body := out.String()
	for _, want := range []string{"→ 400", "0.2s", "Reasoning is mandatory", "learned reasoning_mandatory"} {
		if !strings.Contains(body, want) {
			t.Errorf("the refused attempt's line is missing %q:\n%s", want, body)
		}
	}
	// A start whose end has arrived is not a line of its own: two rows about one
	// attempt would double the log a person reads.
	if strings.Count(body, "in flight") != 1 {
		t.Errorf("only the unmatched start is in flight:\n%s", body)
	}
}

func TestLogsPathPrintsOnlyThePath(t *testing.T) {
	path := fixtureLog(t)
	var out strings.Builder
	if err := runLogsWith([]string{"--path"}, &out, path, stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != path {
		t.Fatalf("--path printed %q, want just %q", got, path)
	}
}

func TestLogsSaysSoWhenTheLogIsSwitchedOff(t *testing.T) {
	var out strings.Builder
	if err := runLogsWith(nil, &out, "", stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "off") {
		t.Fatalf("an off log should say so rather than printing nothing: %q", out.String())
	}
}

func TestLogsOnAMachineThatHasNeverCalledAModelDrawsNothingAndSaysWhereTheLogWouldBe(t *testing.T) {
	commentary := captureAside(t)
	var out strings.Builder
	absent := filepath.Join(t.TempDir(), "logs", "calls.jsonl")
	if err := runLogsWith(nil, &out, absent, stoppedClock(t)); err != nil {
		t.Fatalf("a missing log is not an error: %v", err)
	}
	if got := strings.TrimSpace(out.String()); got != "" {
		t.Fatalf("nothing has been logged, so there is nothing to draw: %q", got)
	}
	if got := strings.TrimSpace(commentary.String()); got != absent {
		t.Fatalf("the aside should still say where the log would be, got %q", got)
	}
}

// TestLogsShowsTheWholeRowAndNotHalfOfIt is the law of this reader: a field
// that is on the record is on the line. The half that used to be dropped — who
// was asked, who answered, the wait before the first token, the moment the
// watch held, and what was done about a silence — is the half somebody opens
// this command to see.
func TestLogsShowsTheWholeRowAndNotHalfOfIt(t *testing.T) {
	var out strings.Builder
	if err := runLogsWith(nil, &out, fixtureLog(t), stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("three calls and nothing else; got %d lines:\n%s", len(lines), out.String())
	}
	refused, answered, inFlight := lines[0], lines[1], lines[2]
	// The router overrode the preference on the call that landed, and that
	// difference is the single most useful thing on the line.
	for _, want := range []string{"auto→coreweave", "first token 0.4s", "rescue at 8.0s",
		"acted hedge", "2 arms", "hedged", "waste $0.0012"} {
		if !strings.Contains(answered, want) {
			t.Errorf("the answered call's line is missing %q: %q", want, answered)
		}
	}
	// Asked for and served by the same machine is one name and not an arrow
	// pointing at itself.
	if !strings.Contains(refused, "deepinfra") || strings.Contains(refused, "deepinfra→") {
		t.Errorf("a lane that served what was asked for prints once: %q", refused)
	}
	// A rescue moment was set on the call still in flight and never reached,
	// which is the row that says it was set in the right place.
	if !strings.Contains(inFlight, "rescue at 30.0s") {
		t.Errorf("the in-flight call's rescue moment is missing: %q", inFlight)
	}
	// The emptiness law: the retry's start row carried no rescue moment and no lane,
	// so nothing stands in for them.
	if strings.Contains(refused, "acted") || strings.Contains(refused, "arms") {
		t.Errorf("a call nothing was done about prints nothing about it: %q", refused)
	}
}

// TestLogsShowsTheActionReasonAndTheRefusedRescue is C4/C5 at the person-facing
// door: the controller's word sits beside its action, a refused hedge says why,
// and an ordinary call grows no placeholder fields.
func TestLogsShowsTheActionReasonAndTheRefusedRescue(t *testing.T) {
	for _, test := range []struct {
		name   string
		record calllog.Record
		want   string
	}{
		{
			"both explanations are present",
			calllog.Record{Action: "hedge", Reason: "rate collapsed", Refused: "budget"},
			"acted hedge · rate collapsed · no rescue: budget",
		},
		{"neither explanation is present", calllog.Record{}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := strings.Join(hedgeFields(test.record), " · "); got != test.want {
				t.Fatalf("hedge fields = %q, want %q", got, test.want)
			}
		})
	}
}

// TestLogsNamesOnlyAPinThatDidNotTravel is C4: the displaced pin sits beside
// the effort that won, while an ordinary pinned-effort row gains no empty word.
func TestLogsNamesOnlyAPinThatDidNotTravel(t *testing.T) {
	displaced := callLogLine(calllog.Record{
		Time: "2026-08-28T21:12:53.000Z", Model: "sim/model",
		Effort: "off", EffortPin: "high", Status: 200,
	}, false, stoppedClock(t)())
	if !strings.Contains(displaced, "sim/model  off  pinned high  → 200") {
		t.Fatalf("a displaced pin is not beside the effort that won: %q", displaced)
	}
	carried := callLogLine(calllog.Record{
		Time: "2026-08-28T21:12:53.000Z", Model: "sim/model",
		Effort: "high", Status: 200,
	}, false, stoppedClock(t)())
	if strings.Contains(carried, "pinned") {
		t.Fatalf("a pin that travelled grew an override reading: %q", carried)
	}
}

func TestLogsFiltersByTagModelAndNode(t *testing.T) {
	path := fixtureLog(t)
	for _, probe := range []struct {
		flags   []string
		want    []string
		notWant []string
	}{
		{[]string{"--tag", "leaf"}, []string{"leaf"}, []string{"compile"}},
		{[]string{"--model", "z-ai/glm-5.3-flash"}, []string{"compile"}, []string{"#build"}},
		{[]string{"--node", "build"}, []string{"#build"}, []string{"compile"}},
		// Combined, and by AND: a tag that is not on that node keeps nothing.
		{[]string{"--tag", "compile", "--node", "build"}, nil, []string{"compile", "leaf"}},
	} {
		var out strings.Builder
		if err := runLogsWith(probe.flags, &out, path, stoppedClock(t)); err != nil {
			t.Fatalf("%v: %v", probe.flags, err)
		}
		body := out.String()
		for _, want := range probe.want {
			if !strings.Contains(body, want) {
				t.Errorf("%v should have kept %q:\n%s", probe.flags, want, body)
			}
		}
		for _, gone := range probe.notWant {
			if strings.Contains(body, gone) {
				t.Errorf("%v should have dropped %q:\n%s", probe.flags, gone, body)
			}
		}
	}
}

// TestLogsByCallIDShowsBothRowsOfThatAttempt: naming one call is asking for its
// whole story, and the story is what went out as well as what came back.
func TestLogsByCallIDShowsBothRowsOfThatAttempt(t *testing.T) {
	var out strings.Builder
	if err := runLogsWith([]string{"--call", "aaaaaaaa"}, &out, fixtureLog(t), stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("both rows of one attempt and nothing else; got %d:\n%s", len(lines), out.String())
	}
	// The row that went out, and NOT called still in flight when its answer is
	// on the line underneath it.
	if !strings.Contains(lines[0], "sent") || strings.Contains(lines[0], "in flight") {
		t.Errorf("the first row is the one that went out: %q", lines[0])
	}
	if !strings.Contains(lines[1], "→ 400") {
		t.Errorf("the second row is the one that came back: %q", lines[1])
	}
}

// TestLogsFiltersByRunAndSaysNothingForARowThatHasNoRun holds the honest half
// of --run: the run id is not written yet, and a row without one never matches
// rather than matching everything.
func TestLogsFiltersByRunAndSaysNothingForARowThatHasNoRun(t *testing.T) {
	path := fixtureLog(t)
	var kept strings.Builder
	if err := runLogsWith([]string{"--run", "r-7f3a"}, &kept, path, stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(kept.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("that run's two answered calls and nothing else; got %d:\n%s", len(lines), kept.String())
	}
	// The leaf call carries no run at all, so it is not this run's.
	if strings.Contains(kept.String(), "#build") {
		t.Errorf("a row with no run of its own is not in any run:\n%s", kept.String())
	}
	var missing strings.Builder
	// A MISS LEAVES ON A NON-ZERO RUNG, which is a different fact from what it
	// says and is pinned in TestAnIdThatIsNotInTheLogIsNotReportedAsSuccess.
	// This test is about the sentence, so it reads past the code rather than
	// treating it as a fault.
	if err := runLogsWith([]string{"--run", "r-none"}, &missing, path, stoppedClock(t)); !isMissRung(err) {
		t.Fatalf("a run nothing belongs to ended %v, want the miss rung", err)
	}
	if got := strings.TrimSpace(missing.String()); got != "no calls for run r-none" {
		t.Errorf("a run nothing belongs to says so: %q", got)
	}
}

// unstampedLog is the log every machine actually has today: not one row on it
// carries a run id, because nothing writes one yet.
func unstampedLog(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "calls.jsonl")
	rows := make([]string, 0, len(fixtureRows()))
	for _, row := range fixtureRows() {
		rows = append(rows, strings.ReplaceAll(row, `"run":"r-7f3a",`, ""))
	}
	if err := os.WriteFile(path, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestLogsTellsAnEmptySearchApartFromAQuestionItCannotAnswer is the whole point
// of these three sentences. A log with no run ids on it cannot say whether a
// run had calls, and answering "no calls for that run" would send a person
// looking for a run that was never recorded.
func TestLogsTellsAnEmptySearchApartFromAQuestionItCannotAnswer(t *testing.T) {
	for _, probe := range []struct {
		name  string
		path  string
		flags []string
		want  string
	}{
		{
			"nothing on this log is stamped with a run at all",
			unstampedLog(t),
			[]string{"--run", "r-7f3a"},
			"no row in this log carries a run id yet",
		},
		{
			"rows do carry runs, and this is not one of them",
			fixtureLog(t),
			[]string{"--run", "r-nosuch"},
			"no calls for run r-nosuch",
		},
		{
			"a call id a person pasted that is not in the file",
			fixtureLog(t),
			[]string{"--call", "deadbeef"},
			"no call deadbeef in this log",
		},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var out strings.Builder
			if err := runLogsWith(probe.flags, &out, probe.path, stoppedClock(t)); !isMissRung(err) {
				t.Fatalf("a lookup that found nothing ended %v, want the miss rung", err)
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			if len(lines) != 1 || lines[0] != probe.want {
				t.Fatalf("%v printed:\n%s\nwant %q and nothing else", probe.flags, out.String(), probe.want)
			}
		})
	}
}

// TestLogsSaysNothingAtAllWhenJSONMatchedNothing: --json is a passthrough, and
// a program parsing the rows must not be handed an English sentence on the end
// of them.
func TestLogsSaysNothingAtAllWhenJSONMatchedNothing(t *testing.T) {
	for _, flags := range [][]string{
		{"--json", "--run", "r-nosuch"},
		{"--json", "--call", "deadbeef"},
		{"--json", "--tag", "nosuchtag"},
	} {
		var out strings.Builder
		if err := runLogsWith(flags, &out, fixtureLog(t), stoppedClock(t)); err != nil {
			t.Fatal(err)
		}
		if out.String() != "" {
			t.Errorf("%v should have printed nothing at all, got %q", flags, out.String())
		}
	}
}

// TestLogsLeavesAnEmptySearchBlankWhereTheBlankIsTheAnswer: a tag or a model
// that matched nothing is a search that came back empty, and the listing
// already says so. Only an id somebody pasted earns a sentence.
func TestLogsLeavesAnEmptySearchBlankWhereTheBlankIsTheAnswer(t *testing.T) {
	path := fixtureLog(t)
	for _, flags := range [][]string{
		{"--tag", "nosuchtag"},
		{"--model", "nosuch/model"},
		{"--node", "nosuchnode"},
	} {
		var out strings.Builder
		if err := runLogsWith(flags, &out, path, stoppedClock(t)); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(out.String()); got != "" {
			t.Errorf("%v matched nothing, so stdout should be empty; got %q", flags, got)
		}
	}
}

// TestLogsJSONPassesTheRowsThroughUntouched: another program reads what comes
// out, so the bytes are the file's own and the path header is not in front of
// them.
func TestLogsJSONPassesTheRowsThroughUntouched(t *testing.T) {
	var out strings.Builder
	if err := runLogsWith([]string{"--json", "--tag", "compile"}, &out, fixtureLog(t), stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	want := fixtureRows()[:4]
	if len(lines) != len(want) {
		t.Fatalf("every compile row, one per line; got %d:\n%s", len(lines), out.String())
	}
	for index, line := range lines {
		if line != want[index] {
			t.Errorf("row %d was rewritten:\n got %s\nwant %s", index, line, want[index])
		}
	}
}

// TestLogsBodySaysSoWhenNothingWasRecorded is what --body does today for almost
// every call: the trace and the failures folder are both written by work that
// has not landed, and saying there is nothing is the truthful answer.
func TestLogsBodySaysSoWhenNothingWasRecorded(t *testing.T) {
	var out strings.Builder
	if err := runLogsWith([]string{"--body", "aaaaaaaa"}, &out, fixtureLog(t), stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "no body recorded for aaaaaaaa" {
		t.Fatalf("--body with nothing on disk said %q", got)
	}
}

// TestLogsBodyPrintsWhatIsOnDisk covers both places a body can be: the trace a
// switched-on run wrote, and the failures folder the one call that went wrong
// is kept in.
func TestLogsBodyPrintsWhatIsOnDisk(t *testing.T) {
	path := fixtureLog(t)
	dir := filepath.Dir(path)
	for _, probe := range []struct {
		where []string
		id    string
		body  string
	}{
		{[]string{"trace", "r-7f3a", "calls"}, "bbbbbbbb", `{"request":"who are you","response":"a model"}`},
		{[]string{"failures"}, "aaaaaaaa", `{"error":"Reasoning is mandatory for this endpoint"}`},
	} {
		folder := filepath.Join(append([]string{dir}, probe.where...)...)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, probe.id+".json"), []byte(probe.body), 0o644); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		if err := runLogsWith([]string{"--body", probe.id}, &out, path, stoppedClock(t)); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(out.String()); got != probe.body {
			t.Errorf("--body %s printed %q, want %q", probe.id, got, probe.body)
		}
	}
}

// TestLogsTailCountsWhatSurvivedTheFilter: --tail is the last N of what a
// person asked to see, not the last N of the file with the rest thrown away
// afterwards — the second reading would show nothing at all on a busy log.
func TestLogsTailCountsWhatSurvivedTheFilter(t *testing.T) {
	var out strings.Builder
	if err := runLogsWith([]string{"--tag", "compile", "--tail", "1"}, &out, fixtureLog(t), stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "→ 200") {
		t.Fatalf("the newest compile call and nothing else:\n%s", out.String())
	}
}

// THE ROW SAYS WHAT THE MONEY BOUGHT. A line that carries a cost and no token
// figures is the one shape a person cannot act on: the bill cannot be checked
// against a price, and the prompt figure — the one that says how full the
// context was — is missing from the only place it is written down (#345).
//
// The counts have always been IN the record; a single unlabelled "tok" segment
// carried the completion half and dropped the prompt half on the floor. The
// original report read a whole-body call's row as having lost both, but the
// rows it was read from had been printed through a key filter that dropped
// them — the adapter's record was never short, and only this line was.
// unlabelledTokens is the segment this change removed: a bare count with the
// unit and nothing saying which count it is. It is a whole-word match so that
// `first token 0.4s`, which is a duration and not a count, does not answer it.
var unlabelledTokens = regexp.MustCompile(`\b\d+ tok\b`)

func TestLogsShowsBothTokenCountsBesideTheCost(t *testing.T) {
	var out strings.Builder
	if err := runLogsWith([]string{"--tail", "2"}, &out, fixtureLog(t), stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	answered := strings.Split(strings.TrimSpace(out.String()), "\n")[0]
	if !strings.Contains(answered, "$0.0003") {
		t.Fatalf("the fixture's answered call should carry a cost: %q", answered)
	}
	for _, want := range []string{"1204 in", "466 out"} {
		if !strings.Contains(answered, want) {
			t.Errorf("a row with a cost should say what it bought; missing %q: %q", want, answered)
		}
	}
	// The unlabelled segment named neither half, so it is gone rather than
	// kept beside the two that do. Matched as a whole word, because `first
	// token 0.4s` is a different segment that happens to start the same way.
	if unlabelledTokens.MatchString(answered) {
		t.Errorf("a token figure that does not say which one it is: %q", answered)
	}
}

// And the emptiness law on the same line: a reply the provider sent no usage
// block for says neither a cost nor a token count, because a zero in either
// place is a figure nobody measured.
func TestLogsShowsNeitherCostNorTokensForAReplyWithNoUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.jsonl")
	line := `{"ts":"2026-08-28T21:12:53.000Z","id":"dddddddd","tag":"gate","model":"z-ai/glm-5.3",` +
		`"messages":2,"stream":true,"attempt":1,"status":200,"ms":900,"finish":"stop"}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := runLogsWith([]string{"--tail", "1"}, &out, path, stoppedClock(t)); err != nil {
		t.Fatal(err)
	}
	row := strings.Split(strings.TrimSpace(out.String()), "\n")[0]
	for _, unwanted := range []string{"$", " in", " out", "0 cached"} {
		if strings.Contains(row, unwanted) {
			t.Errorf("an unmeasured call invented %q: %q", unwanted, row)
		}
	}
	if unlabelledTokens.MatchString(row) {
		t.Errorf("an unmeasured call invented a token count: %q", row)
	}
}

// The whole of #345 end to end: a headless errand, and every end row it leaves
// that carries a cost also carries both token figures.
//
// It runs the real `do` against the scripted endpoint rather than a fixture,
// because the claim under test is about the rows the RUN writes — the compile,
// the grounding pass, the working method, the leaf and the gate — and a fixture
// can only ever restate what this test was written believing.
func TestLogsOnAHeadlessRunShowsBothTokenFiguresOnEveryPricedRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.jsonl")
	t.Setenv(calllog.EnvVar, path)
	calllog.Open("")
	t.Cleanup(func() {
		calllog.Close()
		os.Setenv(calllog.EnvVar, calllog.OffValue)
		calllog.Open("")
	})

	script := newScriptedBrain(t)
	script.gatePasses = true
	script.leafCost = 0.0012
	defer script.close()

	var stdout, stderr strings.Builder
	if err := doErrand(doRequest{
		task:      "count the lines in notes.txt and write the count to count.txt",
		timeout:   60 * time.Second,
		stdout:    &stdout,
		stderr:    &stderr,
		newClient: script.client,
	}); err != nil {
		t.Fatalf("the errand did not settle cleanly: %v\nstderr:\n%s", err, stderr.String())
	}
	calllog.Close()

	records, err := readCallLog(path)
	if err != nil {
		t.Fatal(err)
	}
	priced := 0
	for _, call := range records {
		record := call.record
		if record.Phase == calllog.PhaseStart || record.Cost <= 0 {
			continue
		}
		priced++
		line := callLogLine(record, false, stoppedClock(t)())
		for _, want := range []string{
			fmt.Sprintf("%d in", record.PromptTokens),
			fmt.Sprintf("%d out", record.CompletionTokens),
		} {
			if !strings.Contains(line, want) {
				t.Errorf("a priced %s row is missing %q: %q", record.Tag, want, line)
			}
		}
	}
	if priced == 0 {
		t.Fatal("the run left no priced end row at all, so nothing here was tested")
	}
}

// ── C20: `--tail notanumber` ANSWERED `parse error` ──────────────────────────
//
// Go's own message for a number that would not read is `parse error`, and it
// reached a person through two layers neither of which wrote it for anybody:
//
//	error: invalid value "notanumber" for flag -tail: parse error
//
// It names nothing the person can act on, while `do --timeout` in the same
// binary has always answered `a duration such as 15m or 2h, or a number of
// seconds`. The refusal now says WHICH FLAG, WHAT WAS GIVEN and WHAT IT TAKES.
func TestABadCountFlagSaysWhichFlagWhatWasGivenAndWhatItTakes(t *testing.T) {
	_, errs := captureUsage(t)
	err := runLogsWith([]string{"--tail", "notanumber"}, io.Discard,
		filepath.Join(t.TempDir(), "calls.jsonl"), time.Now)
	if err == nil {
		t.Fatal("a flag that could not be read was accepted")
	}
	refusal := errs.String()
	if strings.Contains(refusal, "parse error") {
		t.Fatalf("the number package's own words still reach the reader:\n%s", refusal)
	}
	for _, want := range []struct{ what, text string }{
		{"which flag", "-tail"},
		{"what was given", `"notanumber"`},
		{"what it takes", "a whole number of calls to show, such as 40"},
	} {
		if !strings.Contains(refusal, want.text) {
			t.Fatalf("the refusal never says %s.\n  said: %s\n  want it to carry %q",
				want.what, refusal, want.text)
		}
	}
}

// A NEGATIVE COUNT IS REFUSED AT THE DOOR, where the sentence can still name
// the flag. Nothing downstream can tell `--tail -5` from an arithmetic mistake.
func TestANegativeCountIsRefusedWhereTheFlagCanStillBeNamed(t *testing.T) {
	_, errs := captureUsage(t)
	if err := runLogsWith([]string{"--tail=-5"}, io.Discard,
		filepath.Join(t.TempDir(), "calls.jsonl"), time.Now); err == nil {
		t.Fatal("a negative count was accepted")
	}
	if !strings.Contains(errs.String(), "not a negative one") {
		t.Fatalf("a negative count was not refused in words:\n%s", errs.String())
	}
	// AND ZERO IS NOT A TYPO. Asking for none of something is a question.
	if err := runLogsWith([]string{"--tail", "0"}, io.Discard,
		filepath.Join(t.TempDir(), "calls.jsonl"), time.Now); err != nil {
		t.Fatalf("--tail 0 was refused: %v", err)
	}
}

// ── C25: A MISS WAS REPORTED AS A SUCCESS ────────────────────────────────────
//
// `codeaf logs --run <id>` for a run that is not in the log printed a sentence
// and left with 0. A script asking whether a run exists could not tell "not
// found" from "found, and it made no calls" without parsing prose — and the two
// mean opposite things. `codeaf notebook retract 999` has always had this right.
func TestAnIdThatIsNotInTheLogIsNotReportedAsSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.jsonl")
	if err := os.WriteFile(path, []byte(`{"call_id":"c1","model":"m","run":"r1"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, probe := range []struct {
		name string
		args []string
		want string
	}{
		{name: "a run nobody logged", args: []string{"--run", "r-nosuch"}, want: "no calls for run r-nosuch"},
		{name: "a call nobody logged", args: []string{"--call", "c-nosuch"}, want: "no call c-nosuch in this log"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			var answer bytes.Buffer
			err := runLogsWith(probe.args, &answer, path, time.Now)
			var status exitStatus
			if !errors.As(err, &status) {
				t.Fatalf("a lookup that found nothing left with success.\n"+
					"  err:  %v\n  said: %q\n  want: a non-zero rung off the ladder", err, answer.String())
			}
			if status != exitCannotRun {
				t.Fatalf("a miss left on rung %d, want %d — the question could not be answered "+
					"and nothing ran", int(status), int(exitCannotRun))
			}
			// AND THE PERSON STILL READS WHY. The code is for the script; the
			// sentence is for whoever typed it.
			if !strings.Contains(answer.String(), probe.want) {
				t.Fatalf("the miss left no sentence behind it.\n  said: %q\n  want: %q",
					answer.String(), probe.want)
			}
		})
	}
}

// AND A SEARCH THAT CAME BACK EMPTY IS STILL A SUCCESS. Only an id somebody
// pasted is a claim that a thing exists; a tag or a model that matched nothing
// is a question with the answer "none", and a listing with no filter at all on
// a machine that has made no calls is a quiet day, not a fault.
func TestASearchThatMatchedNothingIsNotAMiss(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.jsonl")
	if err := os.WriteFile(path, []byte(`{"call_id":"c1","model":"m"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--tag", "nosuch"},
		{"--model", "nosuch/model"},
		{"--node", "nosuch"},
		nil,
		{"--run", "r-nosuch", "--json"},
	} {
		if err := runLogsWith(args, io.Discard, path, time.Now); err != nil {
			t.Fatalf("`codeaf logs %s` was reported as a failure: %v", strings.Join(args, " "), err)
		}
	}
}

// isMissRung says whether a lookup ended the way an id that is not there ends:
// on exitCannotRun, off the one ladder (envelope.go). It is a helper rather than
// an inline check because three tests here are about the SENTENCE a miss leaves
// and none of them is about the code — while
// TestAnIdThatIsNotInTheLogIsNotReportedAsSuccess is about the code and does not
// use this.
func isMissRung(err error) bool {
	var status exitStatus
	return errors.As(err, &status) && status == exitCannotRun
}
