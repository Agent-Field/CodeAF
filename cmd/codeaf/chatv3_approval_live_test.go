package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/approval"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestApprovalGateRejectsUnreadableProfiles(t *testing.T) {
	for _, broken := range []string{"malformed", "unreadable"} {
		for _, posture := range []string{"", session.PostureAllow} {
			for _, projectAllow := range []bool{false, true} {
				name := broken + "/" + posture
				if projectAllow {
					name += "/project-allow"
				}
				t.Run(name, func(t *testing.T) {
					profile := v3Profile(t, map[string]any{
						config.KeyToolApprovalMode: "prompt",
						config.KeyToolApprovals:    "write:deny",
						config.KeyBashApprovals:    "deny git status",
					})
					workspace := t.TempDir()
					if projectAllow {
						projectFile := config.ProjectConfigPath(workspace)
						if err := os.MkdirAll(filepath.Dir(projectFile), 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(projectFile, []byte(`{"tools.approvalMode":"allow"}`), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					gate := &v3ApprovalGate{workspace: workspace, profileDir: profile}
					first, _, err := gate.Build(posture)
					if err != nil {
						t.Fatal(err)
					}
					agent, err := session.New(session.Config{
						Workspace:       workspace,
						Model:           "test/model",
						APIKey:          "fixture",
						BaseURL:         "http://127.0.0.1:1",
						ApprovalGate:    gate,
						ApprovalPolicy:  first,
						ApprovalPosture: posture,
					})
					if err != nil {
						t.Fatal(err)
					}
					defer func() { _ = agent.Close() }()
					path := filepath.Join(profile, "config.json")
					if broken == "malformed" {
						err = os.WriteFile(path, []byte(`{"tools.approvalMode":`), 0o600)
					} else {
						// A directory is unreadable as JSON even when tests run as root.
						if err = os.Rename(path, path+".saved"); err == nil {
							err = os.Mkdir(path, 0o700)
						}
					}
					if err != nil {
						t.Fatal(err)
					}
					policy, _, err := gate.Build(posture)
					if broken == "malformed" {
						if err == nil || policy != nil {
							t.Fatalf("%s profile produced policy %+v, error %v; want a failed build", broken, policy, err)
						}
						wantStanding := session.ApprovalResolution{Posture: session.PostureAsk}
						if projectAllow {
							wantStanding = session.ApprovalResolution{
								Posture: session.PostureAllow,
								Source:  session.ApprovalSourceProject,
								File:    config.ProjectConfigPath(workspace),
							}
						}
						if got := gate.StandingResolution(); got != wantStanding {
							t.Fatalf("malformed profile standing resolution = %+v, want %+v", got, wantStanding)
						}
					} else {
						if err != nil || policy == nil {
							t.Fatalf("unreadable profile must keep interactive startup available: %v", err)
						}
						for _, tool := range []string{"write", "read", "manual", "use_service", "unknown"} {
							if got := policy.Check(tool, nil); got.Action != approval.ActionPrompt {
								t.Errorf("%s = %s; want prompt", tool, got.Action)
							}
						}
						if got := gate.StandingResolution(); got != (session.ApprovalResolution{Posture: session.PostureAsk}) {
							t.Fatalf("unreadable profile standing resolution = %+v, want ask", got)
						}
						// An agent already running when the profile became unreadable must also report ask.
						if got := agent.ResolvedApproval(); got != (session.ApprovalResolution{Posture: session.PostureAsk}) {
							t.Fatalf("live agent resolved approval = %+v, want ask matching enforced policy", got)
						}
						if got := agent.StandingApproval(); got != (session.ApprovalResolution{Posture: session.PostureAsk}) {
							t.Fatalf("live agent standing approval = %+v, want ask matching enforced policy", got)
						}
						// An agent started with the unreadable policy (including --yolo) must report ask.
						started, err := session.New(session.Config{
							Workspace:       workspace,
							Model:           "test/model",
							APIKey:          "fixture",
							BaseURL:         "http://127.0.0.1:1",
							ApprovalGate:    gate,
							ApprovalPolicy:  policy,
							ApprovalPosture: posture,
						})
						if err != nil {
							t.Fatal(err)
						}
						defer func() { _ = started.Close() }()
						if got := started.ResolvedApproval(); got != (session.ApprovalResolution{Posture: session.PostureAsk}) {
							t.Fatalf("started agent resolved approval = %+v, want ask matching enforced policy", got)
						}
					}
					if first.Check("write", json.RawMessage(`{"path":"example.go"}`)).Action != approval.ActionDeny {
						t.Fatal("rebuild changed the immutable previous policy")
					}
				})
			}
		}
	}
}

func TestMalformedProfileMidSessionRetainsLastGoodPolicy(t *testing.T) {
	profile := v3Profile(t, map[string]any{
		config.KeyToolApprovalMode: "prompt",
		config.KeyBashApprovals:    "deny git status",
	})
	workspace := t.TempDir()
	projectFile := config.ProjectConfigPath(workspace)
	if err := os.MkdirAll(filepath.Dir(projectFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectFile, []byte(`{"tools.approvalMode":"allow"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	gate := &v3ApprovalGate{workspace: workspace, profileDir: profile}
	first, _, err := gate.Build("")
	if err != nil {
		t.Fatal(err)
	}
	agent, err := session.New(session.Config{
		Workspace:      workspace,
		Model:          "test/model",
		APIKey:         "fixture",
		BaseURL:        "http://127.0.0.1:1",
		ApprovalGate:   gate,
		ApprovalPolicy: first,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close() }()

	// Corrupt the profile JSON mid-session (not a path error).
	if err := os.WriteFile(filepath.Join(profile, "config.json"), []byte(`{"tools.approvalMode":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := agent.RebuildApprovalGate(); err == nil {
		t.Fatal("RebuildApprovalGate succeeded on malformed profile, want error")
	}
	if got := gate.ProfileReadError(); got != "" {
		t.Fatalf("ProfileReadError on malformed JSON = %q, want empty", got)
	}
	want := session.ApprovalResolution{
		Posture: session.PostureAllow,
		Source:  session.ApprovalSourceProject,
		File:    projectFile,
	}
	if got := gate.StandingResolution(); got != want {
		t.Fatalf("StandingResolution = %+v, want %+v matching retained policy", got, want)
	}
	if got := agent.ResolvedApproval(); got != want {
		t.Fatalf("ResolvedApproval = %+v, want %+v matching retained policy", got, want)
	}
	if got := agent.StandingApproval(); got != want {
		t.Fatalf("StandingApproval = %+v, want %+v matching retained policy", got, want)
	}

	// Enforcement retains the last good policy rather than failing closed to ask-everything:
	// an ordinary command runs and the previously banked deny rule still denies git status.
	runBash := func(cmd string) string {
		t.Helper()
		events, err := agent.SubmitBash(context.Background(), "! "+cmd)
		if err != nil {
			t.Fatalf("SubmitBash(%q): %v", cmd, err)
		}
		var out string
		for ev := range events {
			if ev.Output != "" {
				out += ev.Output
			}
			if ev.Err != nil {
				out += ev.Err.Error()
			}
		}
		return out
	}
	if got := runBash("echo retained-ok"); !strings.Contains(got, "retained-ok") {
		t.Fatalf("SubmitBash(echo) = %q, want retained-ok from retained policy", got)
	}
	if got := runBash("git status"); !strings.Contains(got, "denied by approval rule") {
		t.Fatalf("SubmitBash(git status) = %q, want retained deny rule", got)
	}
}

func TestApprovalGateReusesUnchangedRulesAndReadsSettingsChanges(t *testing.T) {
	profile := v3Profile(t, map[string]any{config.KeyToolApprovalMode: "allow"})
	gate := v3ApprovalGate{workspace: t.TempDir(), profileDir: profile}
	first, _, err := gate.Build("")
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := gate.Build("")
	if err != nil || again != first {
		t.Fatalf("unchanged settings rebuilt their immutable policy: %v", err)
	}
	row, _ := config.NewSettings(config.SettingsOptions{ProfileDir: profile}).Row(config.KeyToolApprovalMode)
	for _, mode := range []string{"prompt", "allow"} {
		if err := row.Apply(mode); err != nil {
			t.Fatal(err)
		}
		policy, _, err := gate.Build("")
		if err != nil || policy == nil || policy.Default != approval.Action(mode) {
			t.Fatalf("saved %s: policy = %+v, error = %v", mode, policy, err)
		}
	}
	for _, change := range []struct {
		key, value, tool, args string
	}{
		{config.KeyToolApprovals, "write:deny", "write", `{"path":"example.go"}`},
		{config.KeyBashApprovals, "deny git status", "bash", `{"command":"git status"}`},
	} {
		row, _ := config.NewSettings(config.SettingsOptions{ProfileDir: profile}).Row(change.key)
		if err := row.Apply(change.value); err != nil {
			t.Fatal(err)
		}
		policy, _, err := gate.Build("")
		if err != nil {
			t.Fatal(err)
		}
		if decision := policy.Check(change.tool, json.RawMessage(change.args)); decision.Action != approval.ActionDeny {
			t.Fatalf("saved %s: next decision = %+v, want deny", change.key, decision)
		}
	}
}

func TestApprovalGateReadsExternalConfigChanges(t *testing.T) {
	profile := v3Profile(t, map[string]any{config.KeyToolApprovalMode: "allow"})
	gate := v3ApprovalGate{workspace: t.TempDir(), profileDir: profile}
	if _, _, err := gate.Build(""); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"prompt", "allow"} {
		// An external writer does not advance this process's settings generation.
		data, _ := json.Marshal(map[string]string{config.KeyToolApprovalMode: mode})
		if err := os.WriteFile(filepath.Join(profile, "config.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		policy, _, err := gate.Build("")
		if err != nil || policy == nil || policy.Default != approval.Action(mode) {
			t.Fatalf("external %s: policy = %+v, error = %v", mode, policy, err)
		}
	}
}

func BenchmarkApprovalGateUnchangedSettings(b *testing.B) {
	profile, workspace := b.TempDir(), b.TempDir()
	fixture := []byte(`{"tools.approvalMode":"prompt","tools.approval":"write:deny","tools.bashPatterns":"allow git status"}`)
	if err := os.WriteFile(filepath.Join(profile, "config.json"), fixture, 0o600); err != nil {
		b.Fatal(err)
	}
	gate := v3ApprovalGate{workspace: workspace, profileDir: profile}
	if _, _, err := gate.Build(""); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, _, err := gate.Build(""); err != nil {
			b.Fatal(err)
		}
	}
}
