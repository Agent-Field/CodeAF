package session

import (
	"context"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	lanes "github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestUnwatchedSessionsStampWithUnwatchedWithoutChangingRole(t *testing.T) {
	t.Cleanup(func() { lanes.UsePatience(1) })
	lanes.UsePatience(1)

	cases := []struct {
		name          string
		configure     func(*Config)
		wantUnwatched bool
		wantPatient   bool
		wantGiveUp    lanes.Role
	}{
		{
			name:          "factory step (unattended non-interactive)",
			configure:     func(c *Config) { c.Interactive = false; c.Unattended = true },
			wantUnwatched: true,
			wantPatient:   true,
			wantGiveUp:    lanes.RoleLeafUnattended,
		},
		{
			name:          "headless chat --once",
			configure:     func(c *Config) { c.Interactive = false; c.Headless = true },
			wantUnwatched: true,
			wantPatient:   true,
			wantGiveUp:    lanes.RoleLeafUnattended,
		},
		{
			name:          "headless chat --once --yolo",
			configure:     func(c *Config) { c.Interactive = false; c.Headless = true; c.Unattended = true },
			wantUnwatched: true,
			wantPatient:   true,
			wantGiveUp:    lanes.RoleLeafUnattended,
		},
		{
			name:          "interactive TUI",
			configure:     func(c *Config) { c.Interactive = true },
			wantUnwatched: false,
			wantPatient:   false,
			wantGiveUp:    lanes.RoleTalk,
		},
		{
			name:          "interactive --yolo",
			configure:     func(c *Config) { c.Interactive = true; c.Unattended = true },
			wantUnwatched: false,
			wantPatient:   false,
			wantGiveUp:    lanes.RoleTalk,
		},
		{
			name:          "desktop / zero-value config",
			configure:     func(c *Config) {},
			wantUnwatched: false,
			wantPatient:   false,
			wantGiveUp:    lanes.RoleTalk,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotRole lanes.Role
			var gotUnwatched, gotPatient bool
			client := &scriptedCompleter{steps: []step{
				func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
					gotRole = provider.RoleFrom(ctx)
					gotUnwatched = provider.Unwatched(ctx)
					gotPatient = provider.PatientRateLimits(ctx)
					return textResponse("ok"), nil
				},
			}}
			agent, _ := newTestAgent(t, client, tc.configure)
			events, err := agent.Submit(t.Context(), "hi")
			if err != nil {
				t.Fatalf("Submit: %v", err)
			}
			for range events {
			}
			if gotRole != lanes.RoleTalk {
				t.Fatalf("role = %q, want %q (must stay unchanged)", gotRole, lanes.RoleTalk)
			}
			if gotUnwatched != tc.wantUnwatched {
				t.Fatalf("Unwatched(ctx) = %v, want %v", gotUnwatched, tc.wantUnwatched)
			}
			if gotPatient != tc.wantPatient {
				t.Fatalf("PatientRateLimits(ctx) = %v, want %v", gotPatient, tc.wantPatient)
			}
			if got, want := agent.giveUp(), tc.wantGiveUp.GiveUp(); got != want {
				t.Fatalf("agent.giveUp() = %s, want %s", got, want)
			}
		})
	}
}

func TestTaskChildOfHeadlessParentInheritsUnwatchedPatience(t *testing.T) {
	t.Cleanup(func() { lanes.UsePatience(1) })
	lanes.UsePatience(1)
	beforePerson := provider.PersonAtTheDoor()
	t.Cleanup(func() { provider.SetPersonAtTheDoor(beforePerson) })
	// Keep a watcher present so laneRole() on InTask stays RoleLeafAttached:
	// unwatched patience must come from WithUnwatched, not a role swap.
	provider.SetPersonAtTheDoor(true)

	parents := []struct {
		name          string
		configure     func(*Config)
		wantUnwatched bool
		wantGiveUp    lanes.Role
	}{
		{
			name:          "headless parent",
			configure:     func(c *Config) { c.Interactive = false; c.Headless = true },
			wantUnwatched: true,
			wantGiveUp:    lanes.RoleLeafUnattended,
		},
		{
			name:          "factory-step parent",
			configure:     func(c *Config) { c.Interactive = false; c.Unattended = true },
			wantUnwatched: true,
			wantGiveUp:    lanes.RoleLeafUnattended,
		},
		{
			name:          "interactive parent",
			configure:     func(c *Config) { c.Interactive = true },
			wantUnwatched: false,
			wantGiveUp:    lanes.RoleLeafAttached,
		},
	}

	for _, tc := range parents {
		t.Run(tc.name, func(t *testing.T) {
			var gotRole lanes.Role
			var gotUnwatched, gotPatient bool
			client := &scriptedCompleter{steps: []step{
				func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
					gotRole = provider.RoleFrom(ctx)
					gotUnwatched = provider.Unwatched(ctx)
					gotPatient = provider.PatientRateLimits(ctx)
					return textResponse("done"), nil
				},
			}}
			parent, _ := newTestAgent(t, client, tc.configure)
			child, err := parent.newChildAgent(Config{
				Workspace: t.TempDir(),
				Model:     "test/model",
				System:    "SYSTEM",
				InTask:    true,
			})
			if err != nil {
				t.Fatalf("newChildAgent: %v", err)
			}
			t.Cleanup(func() { _ = child.Close() })

			events, err := child.Submit(t.Context(), "work")
			if err != nil {
				t.Fatalf("child.Submit: %v", err)
			}
			for range events {
			}
			if gotRole != lanes.RoleLeafAttached {
				t.Fatalf("child role = %q, want %q", gotRole, lanes.RoleLeafAttached)
			}
			if gotUnwatched != tc.wantUnwatched {
				t.Fatalf("child Unwatched(ctx) = %v, want %v", gotUnwatched, tc.wantUnwatched)
			}
			if !gotPatient {
				t.Fatal("task child must always carry PatientRateLimits")
			}
			if got, want := child.giveUp(), tc.wantGiveUp.GiveUp(); got != want {
				t.Fatalf("child.giveUp() = %s, want %s", got, want)
			}
		})
	}

	// Context-level WithUnwatched (used by `codeaf do` default run engine workers)
	// also stretches giveUpOnCtx even when Config itself is not marked Headless.
	worker, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) { c.InTask = true })
	if got, want := worker.giveUpOnCtx(provider.WithUnwatched(context.Background()), "test/model"), lanes.RoleLeafUnattended.GiveUp(); got != want {
		t.Fatalf("worker.giveUpOnCtx(WithUnwatched) = %s, want %s", got, want)
	}
}
