package main

import (
	"flag"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// `codeaf do` reads its wall from CODEAF_DO_TIMEOUT exactly as `codeaf exec`
// reads CODEAF_EXEC_TIMEOUT (exec_test.go): a typed --timeout is a decision and
// wins, a bare number is seconds, a duration is a duration, an unset or empty
// variable leaves the fifteen-minute default, and a value that is not a wall
// stops the run naming the variable.

// doFlagsForTest builds --timeout exactly as runDo does, so the tests exercise
// the real flag package — the fallback turns on flag.Visit reporting what was
// typed, which a stand-in cannot reproduce.
func doFlagsForTest(t *testing.T, args ...string) (*flag.FlagSet, *wallFlag) {
	t.Helper()
	flags := flag.NewFlagSet("do", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	wall := &wallFlag{wall: defaultDoWall}
	flags.Var(wall, "timeout", "")
	if err := flags.Parse(args); err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
	return flags, wall
}

// With nothing in the environment the shipped fifteen-minute default stands.
func TestApplyDoEnvKeepsTheDefaultWall(t *testing.T) {
	flags, wall := doFlagsForTest(t)
	if err := applyDoEnv(flags, fakeEnv(nil), wall); err != nil {
		t.Fatal(err)
	}
	// The default is pinned to its figure too, so the shipped fifteen minutes
	// cannot drift without this noticing.
	if defaultDoWall != 15*time.Minute {
		t.Fatalf("defaultDoWall = %s, want 15m0s", defaultDoWall)
	}
	if wall.wall != defaultDoWall {
		t.Fatalf("timeout = %s, want the default 15m0s", wall.wall)
	}
	// A variable that is set but empty is not a value and must not become one.
	flags, wall = doFlagsForTest(t)
	if err := applyDoEnv(flags, fakeEnv(map[string]string{"CODEAF_DO_TIMEOUT": "   "}), wall); err != nil {
		t.Fatalf("CODEAF_DO_TIMEOUT set to blanks was refused: %v", err)
	}
	if wall.wall != defaultDoWall {
		t.Fatalf("timeout = %s with CODEAF_DO_TIMEOUT blank, want the default 15m0s", wall.wall)
	}
}

// The point of the fallback: a harness sets the wall once in the environment.
// A bare number is seconds, exactly as --timeout 150 is.
func TestApplyDoEnvReadsSeconds(t *testing.T) {
	flags, wall := doFlagsForTest(t)
	if err := applyDoEnv(flags, fakeEnv(map[string]string{"CODEAF_DO_TIMEOUT": " 150 "}), wall); err != nil {
		t.Fatal(err)
	}
	if wall.wall != 150*time.Second {
		t.Fatalf("CODEAF_DO_TIMEOUT=150 gave %s, want 2m30s", wall.wall)
	}
}

// The variable reads a duration too, because the flag it stands in for does:
// CODEAF_DO_TIMEOUT=2m must work wherever --timeout 2m works.
func TestApplyDoEnvReadsADuration(t *testing.T) {
	flags, wall := doFlagsForTest(t)
	if err := applyDoEnv(flags, fakeEnv(map[string]string{"CODEAF_DO_TIMEOUT": "2m"}), wall); err != nil {
		t.Fatalf("CODEAF_DO_TIMEOUT=2m was refused: %v", err)
	}
	if wall.wall != 2*time.Minute {
		t.Fatalf("CODEAF_DO_TIMEOUT=2m gave %s, want 2m0s", wall.wall)
	}
}

// A typed --timeout is a decision and outranks the environment.
func TestApplyDoEnvNeverOverrulesATypedTimeout(t *testing.T) {
	flags, wall := doFlagsForTest(t, "-timeout", "42")
	if err := applyDoEnv(flags, fakeEnv(map[string]string{"CODEAF_DO_TIMEOUT": "2m"}), wall); err != nil {
		t.Fatal(err)
	}
	if wall.wall != 42*time.Second {
		t.Fatalf("timeout = %s, want the typed 42s and not the environment's 2m", wall.wall)
	}
}

// A typo in the wall must stop the run, not be silently dropped: a harness that
// believes it capped every run at 150 seconds because of an unnoticed typo
// measures the wrong thing all night. Zero and below meet the flag's own
// refusal, naming the variable.
func TestApplyDoEnvRefusesValuesThatAreNotWalls(t *testing.T) {
	for _, raw := range []string{"later", "-1", "0", "5 minutes"} {
		flags, wall := doFlagsForTest(t)
		err := applyDoEnv(flags, fakeEnv(map[string]string{"CODEAF_DO_TIMEOUT": raw}), wall)
		if err == nil || !strings.Contains(err.Error(), "CODEAF_DO_TIMEOUT") {
			t.Fatalf("CODEAF_DO_TIMEOUT=%s answered %v, want a refusal naming the variable", raw, err)
		}
		if wall.wall != defaultDoWall {
			t.Fatalf("CODEAF_DO_TIMEOUT=%s moved the wall to %s before being refused", raw, wall.wall)
		}
	}
}

// The help text is where a harness author finds out the variable exists.
func TestUsageMentionsDoEnvironmentTimeout(t *testing.T) {
	if !strings.Contains(environmentText, "CODEAF_DO_TIMEOUT") {
		t.Fatal("`codeaf help env` does not mention CODEAF_DO_TIMEOUT")
	}
	// The flag's own help line names its fallback, as exec's --timeout does.
	// It is read through the real door: `codeaf do --help` is the page a person
	// has open when they wonder whether the wall can come from somewhere else.
	out, _ := captureUsage(t)
	if code := exitCodeOf(runDo([]string{"--help"})); code != 0 {
		t.Fatalf("`codeaf do --help` left with %d", code)
	}
	if !strings.Contains(out.String(), "CODEAF_DO_TIMEOUT") {
		t.Fatalf("`codeaf do --help` does not name CODEAF_DO_TIMEOUT on --timeout:\n%s", out.String())
	}
}

// HEADLESS.md is a contract other people program against, so the do wall's
// fallback has to be in both of its tables.
func TestHeadlessDocumentsDoTimeoutEnv(t *testing.T) {
	raw, err := os.ReadFile("../../docs/HEADLESS.md")
	if err != nil {
		t.Fatal(err)
	}
	document := string(raw)
	if !strings.Contains(document, "`CODEAF_DO_TIMEOUT` | `--timeout` | a duration, or a bare number of seconds |") {
		t.Fatal("docs/HEADLESS.md's environment table has no CODEAF_DO_TIMEOUT row")
	}
	if !strings.Contains(document, "| `CODEAF_DO_TIMEOUT` | unset | `codeaf do` only:") {
		t.Fatal("docs/HEADLESS.md's environment reference has no CODEAF_DO_TIMEOUT row")
	}
}
