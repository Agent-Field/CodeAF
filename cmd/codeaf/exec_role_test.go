package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/config"
	lanes "github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/session"
)

// TestTheExecDoorRunsAsALeafSomebodyIsWatching is the door's half of the
// `lane.talk` scope.
//
// THE MEASURED FAILURE (2026-09-13). With `routing: simple` and a machine
// pinned, `codeaf exec --model … --debug` put a body on the wire carrying
// `provider: null`: the pin a person had written was not demanded, and nothing
// said so. The cause was here — this command named no role at all, so every
// call it made read as [lane.RoleUnknown], which is a hidden background errand,
// and the routing row's demand rides only the calls a person is reading.
//
// The other half is internal/provider's: a visible role draws the pin under
// `simple` and an unattended one does not
// (TestUnderSimpleOnlyThePersonsOwnTurnCarriesTheTalkPin).
func TestTheExecDoorRunsAsALeafSomebodyIsWatching(t *testing.T) {
	beforeTTY := typedDoorIsTerminal
	beforePerson := provider.PersonAtTheDoor()
	t.Cleanup(func() {
		typedDoorIsTerminal = beforeTTY
		provider.SetPersonAtTheDoor(beforePerson)
	})
	typedDoorIsTerminal = func() bool { return true }
	provider.SetPersonAtTheDoor(false)

	ctx := leafDoorContext(context.Background())
	role := provider.RoleFrom(ctx)
	if role != lanes.RoleLeafAttached {
		t.Fatalf("`codeaf exec` runs as %q, want the leaf somebody is watching", role)
	}
	if !provider.PersonAtTheDoor() {
		t.Fatal("terminal leafDoorContext must mark PersonAtTheDoor true")
	}
	if provider.Unwatched(ctx) || provider.PatientRateLimits(ctx) {
		t.Fatal("terminal leafDoorContext must keep watched non-patient posture")
	}
	// THE CLAIM IS WHAT THE TABLE MAKES OF IT, and the table is the authority:
	// a role is only the person's own turn to everything downstream if it reads
	// as visible there (internal/lane's roles.go).
	if !role.Visible() {
		t.Fatalf("%q is not a role anybody is reading, so a pinned run would still go out bare", role)
	}
	// AND A NODE A SPAWNER LAUNCHED IS STILL NOT. The subharness asks its own
	// questions under this role (subharness_env.go) and it must stay the
	// conservative reading: nobody is waiting on one, so it buys no speed with
	// somebody's money and demands no machine of its own.
	if lanes.RoleLeafUnattended.Visible() {
		t.Fatal("an unattended leaf now reads as watched, which puts every spawned node back on the person's pin")
	}
}

func TestTheExecDoorWithoutATerminalStampsUnwatchedAndKeepsRoleAndPerson(t *testing.T) {
	beforeTTY := typedDoorIsTerminal
	beforePerson := provider.PersonAtTheDoor()
	t.Cleanup(func() {
		lanes.UsePatience(1)
		typedDoorIsTerminal = beforeTTY
		provider.SetPersonAtTheDoor(beforePerson)
	})
	typedDoorIsTerminal = func() bool { return false }
	provider.SetPersonAtTheDoor(false)

	ctx := leafDoorContext(context.Background())
	if got := provider.RoleFrom(ctx); got != lanes.RoleLeafAttached {
		t.Fatalf("non-terminal leafDoorContext role = %q, want %q (role must stay unchanged)", got, lanes.RoleLeafAttached)
	}
	if !provider.PersonAtTheDoor() {
		t.Fatal("non-terminal leafDoorContext must leave PersonAtTheDoor true")
	}
	if !provider.Unwatched(ctx) {
		t.Fatal("non-terminal leafDoorContext must stamp WithUnwatched")
	}
	if !provider.PatientRateLimits(ctx) {
		t.Fatal("non-terminal leafDoorContext must enable patient rate limits")
	}
	if got, want := provider.GiveUpFor(ctx, provider.RoleFrom(ctx)), lanes.RoleLeafUnattended.GiveUp(); got != want {
		t.Fatalf("non-terminal leafDoorContext GiveUpFor = %s, want %s", got, want)
	}
}

func TestResponseAttemptsReachesTheExecDeadline(t *testing.T) {
	beforeTTY := typedDoorIsTerminal
	beforePerson := provider.PersonAtTheDoor()
	t.Cleanup(func() {
		lanes.UsePatience(1)
		typedDoorIsTerminal = beforeTTY
		provider.SetPersonAtTheDoor(beforePerson)
	})
	typedDoorIsTerminal = func() bool { return false }

	profileDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(profileDir, "config.json"), []byte(`{"response.attempts": 2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.ProfileDirEnv, profileDir)
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv("CODEAF_RESPONSE_ATTEMPTS", "")

	if _, err := config.Load(); err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	ctx := leafDoorContext(context.Background())
	got := provider.GiveUpFor(ctx, provider.RoleFrom(ctx))
	want := 2 * 3 * lanes.TurnGiveUp
	if got != want {
		t.Fatalf("non-terminal exec GiveUpFor with response.attempts=2 = %s, want %s", got, want)
	}

	t.Setenv("CODEAF_RESPONSE_ATTEMPTS", "3")
	if _, err := config.Load(); err != nil {
		t.Fatalf("config.Load with env: %v", err)
	}
	gotEnv := provider.GiveUpFor(ctx, provider.RoleFrom(ctx))
	wantEnv := 3 * 3 * lanes.TurnGiveUp
	if gotEnv != wantEnv {
		t.Fatalf("non-terminal exec GiveUpFor with CODEAF_RESPONSE_ATTEMPTS=3 = %s, want %s", gotEnv, wantEnv)
	}
}

func TestThePlanDoorStaysWatchedWithoutATerminal(t *testing.T) {
	beforeTTY := typedDoorIsTerminal
	beforePerson := provider.PersonAtTheDoor()
	t.Cleanup(func() {
		lanes.UsePatience(1)
		typedDoorIsTerminal = beforeTTY
		provider.SetPersonAtTheDoor(beforePerson)
	})
	typedDoorIsTerminal = func() bool { return false }
	provider.SetPersonAtTheDoor(false)

	ctx := typedDoorContext(context.Background())
	if got := provider.RoleFrom(ctx); got != lanes.RoleLeafAttached {
		t.Fatalf("plan door (typedDoorContext) without terminal role = %q, want %q", got, lanes.RoleLeafAttached)
	}
	if !provider.PersonAtTheDoor() {
		t.Fatal("plan door (typedDoorContext) without terminal must keep PersonAtTheDoor true")
	}
	if provider.Unwatched(ctx) {
		t.Fatal("plan door (typedDoorContext) without terminal must not stamp WithUnwatched")
	}
	if provider.PatientRateLimits(ctx) {
		t.Fatal("plan door (typedDoorContext) without terminal must keep non-patient rate limits")
	}
	if got, want := provider.GiveUpFor(ctx, provider.RoleFrom(ctx)), lanes.TurnGiveUp; got != want {
		t.Fatalf("plan door (typedDoorContext) GiveUpFor = %s, want %s", got, want)
	}
}

type recordedBeltCall struct {
	role      lanes.Role
	unwatched bool
	patient   bool
	giveUp    time.Duration
}

type recordingBeltCompleter struct {
	inner session.Completer
	mu    sync.Mutex
	calls []recordedBeltCall
}

func (r *recordingBeltCompleter) CompleteWithMessages(ctx context.Context, msgs []ai.Message, opts ...ai.Option) (*ai.Response, error) {
	role := provider.RoleFrom(ctx)
	r.mu.Lock()
	r.calls = append(r.calls, recordedBeltCall{
		role:      role,
		unwatched: provider.Unwatched(ctx),
		patient:   provider.PatientRateLimits(ctx),
		giveUp:    provider.GiveUpFor(ctx, role),
	})
	r.mu.Unlock()
	return r.inner.CompleteWithMessages(ctx, msgs, opts...)
}

func TestDefaultDoRunEngineStampsUnwatchedWithoutChangingRole(t *testing.T) {
	// The default do command runs in its own process. Another test's open
	// conversation also counts as a watcher, even with the terminal and
	// person-at-the-door flags cleared. Exercise both modes in a fresh CLI.
	const child = "GO_TEST_DO_ROLE_CHILD"
	if os.Getenv(child) != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-test.timeout=3m")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("do role test: %v\n%s", err, out)
		}
		return
	}

	t.Run("without terminal", func(t *testing.T) {
		beforeTTY := typedDoorIsTerminal
		beforePerson := provider.PersonAtTheDoor()
		t.Cleanup(func() {
			lanes.UsePatience(1)
			typedDoorIsTerminal = beforeTTY
			provider.SetPersonAtTheDoor(beforePerson)
		})
		typedDoorIsTerminal = func() bool { return false }
		provider.SetPersonAtTheDoor(false)

		beltRunEnv(t)
		t.Setenv("CODEAF_PLANDB_BIN", beltPlandbDoor(t))
		t.Setenv("CODEAF_RESPONSE_ATTEMPTS", "2")
		workspace := beltRepoWorkspace(t)

		recorder := &recordingBeltCompleter{inner: finishingSeat(0)}
		var stdout, stderr strings.Builder
		if err := doErrand(doRequest{
			task: "write out.txt", workspace: workspace, asJSON: true, yesSpend: true,
			timeout: 60 * time.Second, stdout: &stdout, stderr: &stderr,
			newBeltCompleter: func(string) session.Completer { return recorder },
		}); err != nil {
			t.Fatalf("doErrand: %v\n%s", err, stderr.String())
		}
		if len(recorder.calls) == 0 {
			t.Fatal("default do run engine made no completion calls")
		}
		wantGiveUp := 2 * 3 * lanes.TurnGiveUp
		var leafCalls int
		for i, call := range recorder.calls {
			if call.role == lanes.RoleAuxiliary || call.role == lanes.RoleMemory {
				continue
			}
			leafCalls++
			if call.role != lanes.RoleLeafUnattended {
				t.Fatalf("call %d role = %q, want %q (role must stay unchanged)", i, call.role, lanes.RoleLeafUnattended)
			}
			if !call.unwatched {
				t.Fatalf("call %d unwatched = false, want true", i)
			}
			if !call.patient {
				t.Fatalf("call %d patient = false, want true", i)
			}
			if call.giveUp != wantGiveUp {
				t.Fatalf("call %d GiveUpFor = %s, want %s", i, call.giveUp, wantGiveUp)
			}
		}
		if leafCalls == 0 {
			t.Fatalf("default do run engine made no leaf turn calls (total calls=%d)", len(recorder.calls))
		}
		if provider.PersonAtTheDoor() {
			t.Fatal("the default do road must not mark a person at the door")
		}
	})

	t.Run("with terminal", func(t *testing.T) {
		beforeTTY := typedDoorIsTerminal
		beforePerson := provider.PersonAtTheDoor()
		t.Cleanup(func() {
			lanes.UsePatience(1)
			typedDoorIsTerminal = beforeTTY
			provider.SetPersonAtTheDoor(beforePerson)
		})
		typedDoorIsTerminal = func() bool { return true }
		provider.SetPersonAtTheDoor(false)

		beltRunEnv(t)
		t.Setenv("CODEAF_PLANDB_BIN", beltPlandbDoor(t))
		t.Setenv("CODEAF_RESPONSE_ATTEMPTS", "")
		workspace := beltRepoWorkspace(t)

		recorder := &recordingBeltCompleter{inner: finishingSeat(0)}
		var stdout, stderr strings.Builder
		if err := doErrand(doRequest{
			task: "write out.txt", workspace: workspace, asJSON: true, yesSpend: true,
			timeout: 60 * time.Second, stdout: &stdout, stderr: &stderr,
			newBeltCompleter: func(string) session.Completer { return recorder },
		}); err != nil {
			t.Fatalf("doErrand: %v\n%s", err, stderr.String())
		}
		if len(recorder.calls) == 0 {
			t.Fatal("terminal do run engine made no completion calls")
		}
		var leafCalls int
		for i, call := range recorder.calls {
			if call.role == lanes.RoleAuxiliary || call.role == lanes.RoleMemory {
				continue
			}
			leafCalls++
			if call.role != lanes.RoleLeafUnattended {
				t.Fatalf("terminal call %d role = %q, want %q (the default road's role is its own)", i, call.role, lanes.RoleLeafUnattended)
			}
			if call.unwatched {
				t.Fatalf("terminal call %d unwatched = true, want false", i)
			}
			if want := lanes.RoleLeafUnattended.GiveUp(); call.giveUp != want {
				t.Fatalf("terminal call %d GiveUpFor = %s, want %s", i, call.giveUp, want)
			}
		}
		if leafCalls == 0 {
			t.Fatalf("terminal do run engine made no leaf turn calls (total calls=%d)", len(recorder.calls))
		}
		if provider.PersonAtTheDoor() {
			t.Fatal("the default do road must not mark a person at the door, terminal or not")
		}
	})
}
