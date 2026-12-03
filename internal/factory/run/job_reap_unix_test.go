//go:build linux || darwin

package run

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A JOB THAT ENDS LEAVES NOTHING RUNNING IN ITS FOLDER. After job 11 merged and
// job 7 was Done, `vite --port 5899` and a Proof step's `bash -> python3 -m
// http.server 5901` were still alive under state/v3/factory/work/* (t-r4vq,
// reopening t-cpqv and t-k77o): the step marker reaps only what carries it, and
// those servers did not. Whatever a job started in its own worktree — a
// backgrounded `sleep 300 &`, a nohup'd http.server, a setsid child that
// cleared its environment — is ended when the job is Done and when it is
// cancelled, marker or no marker.
func TestAJobThatEndsLeavesNoProcessInItsFolder(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not on this machine")
	}
	// A step's scratch folder (ScratchDir) is the job's too: job 15 on the
	// factory-rel live check had Plan start `python3 -m http.server 5911`
	// there, outside the worktree, with only the agent's run marker.
	t.Setenv("TMPDIR", t.TempDir())
	for _, c := range []struct{ ending, where string }{{"done", "worktree"}, {"cancel", "worktree"}, {"done", "scratch"}, {"cancel", "scratch"}} {
		ending, where := c.ending, c.where
		t.Run(ending+"/"+where, func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			id, err := st.Add(context.Background(), factory.Item{Repo: "acme/web", Title: "x", Kind: factory.KindIssue, Cap: factory.DefaultJobBudget,
				Stages: []factory.Stage{{Name: "proof", Kind: factory.StageChat, On: true, Until: factory.UntilDone}}})
			if err != nil {
				t.Fatal(err)
			}
			work := t.TempDir()
			pids := filepath.Join(t.TempDir(), "pids")
			started := make(chan error, 1)
			r := New(Options{
				Store:   st,
				Workdir: func(factory.Item) (string, error) { return work, nil },
				Exec: map[factory.StageKind]Executor{factory.StageChat: ExecutorFunc(func(ctx context.Context, job Job) (factory.StageResult, error) {
					dir := job.Dir
					if where == "scratch" {
						dir = ScratchDir(job.Dir)
						if err := os.MkdirAll(dir, 0o700); err != nil {
							started <- err
							return factory.StageResult{}, err
						}
					}
					started <- startEscapingServers(dir, pids)
					if ending == "cancel" {
						<-ctx.Done()
						return factory.StageResult{}, ctx.Err()
					}
					return factory.StageResult{Done: true}, nil
				})},
			})
			if err := r.Launch(id); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-started:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the step never ran")
			}
			running := readPids(t, pids)
			t.Cleanup(func() {
				for _, pid := range running {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			})
			if ending == "cancel" {
				if err := r.Stop(id); err != nil {
					t.Fatal(err)
				}
			}
			for deadline := time.Now().Add(15 * time.Second); r.Running(id) && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			}
			if r.Running(id) {
				t.Fatal("the job never ended")
			}
			for _, pid := range running {
				if !gone(pid, 3*time.Second) {
					out, _ := exec.Command("ps", "-o", "pid=,command=", "-p", strconv.Itoa(pid)).Output()
					t.Errorf("after %s, %s left in the job's %s is still running", ending, strings.TrimSpace(string(out)), where)
				}
			}
		})
	}
}

// startEscapingServers starts, in dir and without any marker, the three ways a
// server outlives the shell that started it, and writes their pids to file.
func startEscapingServers(dir, file string) error {
	script := fmt.Sprintf(`sleep 300 >/dev/null 2>&1 &
echo $! >> %[1]q
nohup python3 -m http.server 0 --bind 127.0.0.1 >/dev/null 2>&1 &
echo $! >> %[1]q
setsid sh -c 'env -i sleep 301 >/dev/null 2>&1 & echo $! >> %[1]q' >/dev/null 2>&1 &
for i in $(seq 100); do [ "$(wc -l < %[1]q)" -ge 3 ] && exit 0; sleep 0.05; done
exit 1`, file)
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	return cmd.Run()
}

func readPids(t *testing.T, file string) []int {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for _, field := range strings.Fields(string(raw)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	if len(pids) != 3 {
		t.Fatalf("pids %v", pids)
	}
	return pids
}
