//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	codeafexec "github.com/Agent-Field/codeaf/internal/exec"
	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/factory"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/processgroup"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestFactoryStepSeatSurvivesSeating(t *testing.T) {
	spec := factoryrun.ConversationSpec{Item: factory.Item{Starter: "example"}, ProcessMarker: "job"}
	cfg := session.Config{Seat: factoryStepSeat(nil, spec, "test")}
	want := append(factoryrun.StepGitEnvironment(spec.Item),
		processgroup.StepMarkerEnv+"=test", processgroup.JobMarkerEnv+"=job")
	check := func(when string, seat executor.Seat) {
		t.Helper()
		env := executor.SeatEnvironment(seat)
		for _, entry := range want {
			if !slices.Contains(env, entry) {
				t.Errorf("%s seating: missing %s", when, entry)
			}
		}
	}
	check("before", cfg.Seat)
	cfg, claim := v3SeatedPending(cfg)
	defer claim(false)
	check("after", cfg.Seat)
}

func TestFactoryStageCommitIdentity(t *testing.T) {
	root := resolvedTempDir(t)
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv(home.EnvVar, filepath.Join(root, "state"))
	t.Setenv(config.ProfileDirEnv, "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	workspace := filepath.Join(root, "work")
	gitT(t, root, "init", "-q", workspace)
	gitT(t, workspace, "config", "user.name", "Runner")
	gitT(t, workspace, "config", "user.email", "runner@example.org")
	// Record the markers in the commit so the assertions see what the shell saw.
	command := `git commit --allow-empty -m "step=$` + processgroup.StepMarkerEnv + ` job=$` + processgroup.JobMarkerEnv + `"`
	args, _ := json.Marshal(map[string]string{"command": command})
	model := newScriptedStageModel(t, stageCall{"bash", string(args)}, stageCall{"stage_result", stageModelReport})
	spec := factoryrun.ConversationSpec{Item: factory.Item{Starter: "example"}, ProcessMarker: "job"}
	cfg, err := (stageMaker{}).stageConfig(spec, resolvedTempDir(t), workspace)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Model, cfg.APIKey, cfg.BaseURL = "stub/chat", "stub", model.server.URL
	cfg.Stage, cfg.Unattended = &repairReportDoor{}, true
	cfg.ApprovalPolicy, err = stageAllowPolicy()
	if err != nil {
		t.Fatal(err)
	}
	agent, _, err := openFactoryStageAgent(cfg, workspace, spec, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer closeV3Agent(agent)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	events, err := agent.Submit(ctx, "commit the change")
	if err != nil {
		t.Fatal(err)
	}
	for event := range events {
		if event.Kind == session.EventError {
			t.Fatal(event.Text)
		}
	}
	const identity = "example <example@users.noreply.github.com>"
	if got := gitT(t, workspace, "log", "-1", "--format=%an <%ae> %cn <%ce>"); got != identity+" "+identity {
		t.Errorf("author and committer = %q, want %s for both", got, identity)
	}
	subject := gitT(t, workspace, "log", "-1", "--format=%s")
	if subject != "step=test job=job" {
		t.Errorf("missing step or job marker in %q", subject)
	}
}

func TestFactoryStepGitIdentity(t *testing.T) {
	const show = `printf '%s <%s> %s <%s>' "$GIT_AUTHOR_NAME" "$GIT_AUTHOR_EMAIL" "$GIT_COMMITTER_NAME" "$GIT_COMMITTER_EMAIL"`
	const commit = `set -e
git init -q
git config user.useConfigOnly true
(unset GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL
 git -c user.name=Teammate -c user.email=other@example.org commit -q --allow-empty -m previous)
git commit -q --allow-empty -m step
git log -1 --format='%an <%ae> %cn <%ce>'`
	for _, tc := range []struct {
		name, person, want, script string
		fenced                     bool
	}{
		{"person", "@OctoCat", "octocat", show, false},
		{"fallback", "", "codeaf", show, false},
		{"commit", "@OctoCat", "octocat", commit, false},
		{"fenced", "@OctoCat", "octocat", show, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := resolvedTempDir(t)
			empty := resolvedTempDir(t)
			t.Setenv("HOME", empty)
			t.Setenv(home.EnvVar, resolvedTempDir(t))
			spec := factoryrun.ConversationSpec{Item: factory.Item{Starter: tc.person}}
			seat := factoryStepSeat(nil, spec, "test")
			if tc.fenced {
				needWholeFence(t)
				fence, err := factoryStepFence(dir, "")
				if err != nil {
					t.Fatal(err)
				}
				seat = executor.WithFence(seat, fence)
			}
			env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + empty, "XDG_CONFIG_HOME=" + empty,
				"GIT_CONFIG_GLOBAL=" + empty + "/gitconfig", "GIT_CONFIG_NOSYSTEM=1"}
			if tc.script != commit {
				env = append(env, "GIT_AUTHOR_NAME=inherited", "GIT_AUTHOR_EMAIL=inherited",
					"GIT_COMMITTER_NAME=inherited", "GIT_COMMITTER_EMAIL=inherited")
			}
			req := executor.ExecRequest{Argv: []string{"sh", "-c", tc.script}, Env: codeafexec.JobShellEnv(env)}
			result, err := seat.In(dir).Exec(t.Context(), req, nil)
			if err != nil || result.Exit != 0 {
				t.Fatalf("shell exit %d: %v %s", result.Exit, err, result.Stderr)
			}
			id := tc.want + " <" + tc.want + "@users.noreply.github.com>"
			if got := strings.TrimSpace(string(result.Stdout)); got != id+" "+id {
				t.Fatalf("author and committer = %q, want %s for both", got, id)
			}
		})
	}
}
