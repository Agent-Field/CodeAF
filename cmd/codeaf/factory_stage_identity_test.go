//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"

	codeafexec "github.com/Agent-Field/codeaf/internal/exec"
	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/factory"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/home"
)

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
