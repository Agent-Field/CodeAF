// Package canvasrpc runs canvas-core for an organization server.
//
// An organization's canvases live on its server, and every read and write of
// one goes through the `canvas` command's server door, `canvas rpc` (the desk
// repository's crates/canvas, CONTRACT §10): one JSON request on stdin, one
// JSON answer on stdout. NOTHING ABOUT A CANVAS IS RE-IMPLEMENTED IN GO — the
// validation, the op log, versions, marks and the one-writer-per-frame rule
// are canvas-core's, exactly as on a laptop, so an org canvas and a Personal
// canvas cannot drift apart.
//
// The server decides who is asking and whether they may; this package only
// carries the request. Requests for one canvas are taken one at a time, so a
// hand check and the write it guards are never split by another person's
// write.
package canvasrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/env"
)

// BinEnv names the `canvas` binary when it is not beside codeaf or on PATH.
const BinEnv = "CODEAF_CANVAS_BIN"

// callTimeout bounds one request: canvas-core answers in milliseconds, and a
// request that hangs must not hold a canvas's turn forever.
const callTimeout = 30 * time.Second

// maxAnswer bounds what one answer may be (a large canvas's snapshot or op
// log), so a runaway answer is refused rather than read into memory whole.
const maxAnswer = 64 << 20

// Find is the `canvas` binary this server runs, or "" when it has none: the
// one $CODEAF_CANVAS_BIN names, else `canvas` beside the running codeaf, else
// `canvas` on PATH. A server without one keeps no canvases, and says so by
// leaving the routes off rather than answering every one with an error.
func Find() string {
	if p := strings.TrimSpace(env.Get(BinEnv)); p != "" {
		if runnable(p) {
			return p
		}
		return ""
	}
	if exe, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(exe), "canvas"); runnable(p) {
			return p
		}
	}
	if p, err := exec.LookPath("canvas"); err == nil {
		return p
	}
	return ""
}

func runnable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
}

// Error is canvas-core's refusal: a stable code (invalid, not_found, stale,
// usage, io, db, …) and a sentence that says what to fix.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Sidecar runs `Bin rpc --root Root`. Root holds one directory per canvas.
type Sidecar struct {
	Bin  string
	Root string

	mu    sync.Mutex
	turns map[string]chan struct{}
}

// New is a sidecar keeping its canvases under root.
//
// The root is kept as its real path: canvas-core names a canvas's manager and
// an agent's seat by the working directory it reads, which is always the real
// one, so a root under a symlink (macOS's /var is /private/var) would seat an
// agent canvas-core then does not recognize.
func New(bin, root string) *Sidecar {
	return &Sidecar{Bin: bin, Root: realPath(root), turns: map[string]chan struct{}{}}
}

// realPath is path with its symlinks resolved, even when its last folders
// are not made yet: the deepest one that exists is resolved and the rest
// kept as they are.
func realPath(path string) string {
	if path == "" {
		return path
	}
	path = filepath.Clean(path)
	rest := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return path
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

// turn serializes work on one canvas. An empty id shares a turn for requests
// that create a canvas, and the channel lets an RPC stop waiting on cancellation.
func (s *Sidecar) turn(id string) chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turns == nil {
		s.turns = map[string]chan struct{}{}
	}
	m := s.turns[id]
	if m == nil {
		m = make(chan struct{}, 1)
		s.turns[id] = m
	}
	return m
}

// Call sends req (a JSON object with a "cmd") about canvas id and decodes the
// answer into out (nil to drop it). A refusal is an [*Error]; anything else
// that goes wrong (the binary missing, killed, an answer that is not JSON) is
// a plain error.
func (s *Sidecar) Call(ctx context.Context, id string, req map[string]any, out any) error {
	raw, err := s.Raw(ctx, id, req)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// Raw is [Sidecar.Call]'s answer as canvas-core wrote it.
func (s *Sidecar) Raw(ctx context.Context, id string, req map[string]any) (json.RawMessage, error) {
	if id != "" {
		req["id"] = id
	}
	in, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.Root, 0o700); err != nil {
		return nil, err
	}
	turn := s.turn(id)
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-ctx.Done():
		// exec reports the existing cancellation error without starting the
		// program when the context has already ended.
	}
	// canvas-core reads no other setting for rpc; a clean environment keeps
	// the server's own (its tokens, its HOME) out of the child.
	return s.exec(ctx, callTimeout, []string{"rpc", "--root", s.Root}, "", []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}, in)
}

// commandTimeout bounds one agent command: a few are slower than an rpc
// (a table import, a large page), none is a wait.
const commandTimeout = 60 * time.Second

// AgentActor is who an organization's agent writes a canvas as. A canvas
// keeps it in its op log and its members; the desk shows it as the agent.
const AgentActor = "afi"

// Command runs one `canvas` command for the organization's agent: args are
// the words after `canvas`, run in dir (where the files it names are) with
// stdin, writing as [AgentActor] into this server's canvas root. Commands on
// one canvas take the same turn as the server's own requests about it, so
// the agent's write and a person's never interleave. The answer is the
// command's one JSON value; a refusal is an [*Error].
//
// THE CALLER HAS ALREADY DECIDED THE COMMAND MAY RUN: which verbs, which
// canvas, which files. This only carries it, with an environment that names
// nothing of the server's own but the root.
func (s *Sidecar) Command(ctx context.Context, id string, args []string, dir string, stdin []byte) (json.RawMessage, error) {
	return s.CommandAs(ctx, id, "", args, dir, stdin)
}

// ViewerEnv names, to the `canvas` command line, the person a command is run
// for (`person:<handle>`). canvas-core then reads as that person: `show`,
// `marks`, `asset list` and `doc-reply` reach only what they are shown. It is
// read from the environment and never from a flag, so nothing in a command's
// own words can name another reader. A canvas program from before the
// variable ignores it, which is why the caller still cuts a read's answer to
// that person's view itself.
const ViewerEnv = "WORKAF_CANVAS_VIEWER"

// CommandAs is [Sidecar.Command] run for viewer, the person the agent is
// answering. An empty viewer names nobody, as Command does.
func (s *Sidecar) CommandAs(ctx context.Context, id, viewer string, args []string, dir string, stdin []byte) (json.RawMessage, error) {
	if err := os.MkdirAll(s.Root, 0o700); err != nil {
		return nil, err
	}
	turn := s.turn(id)
	turn <- struct{}{}
	defer func() { <-turn }()
	env := []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "HOME=" + dir, "WORKAF_CANVAS_ROOT=" + s.Root, "CODEAF_AGENT_DID=" + AgentActor}
	if viewer != "" {
		env = append(env, ViewerEnv+"="+viewer)
	}
	return s.exec(ctx, commandTimeout, append([]string{"--root", s.Root}, args...), dir, env, stdin)
}

// exec runs the binary once and reads its one JSON answer.
func (s *Sidecar) exec(ctx context.Context, timeout time.Duration, args []string, dir string, env []string, in []byte) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Bin, args...)
	cmd.Stdin = bytes.NewReader(in)
	cmd.Dir = dir
	cmd.Env = env
	var stdout limited
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	if stdout.over {
		return nil, fmt.Errorf("the canvas answer is larger than %d bytes", maxAnswer)
	}
	answer := bytes.TrimSpace(stdout.buf.Bytes())
	var refused struct {
		Error *Error `json:"error"`
	}
	if len(answer) > 0 && json.Unmarshal(answer, &refused) == nil && refused.Error != nil && refused.Error.Code != "" {
		return nil, refused.Error
	}
	if runErr != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("the canvas did not answer within %s", timeout)
		}
		return nil, fmt.Errorf("the canvas program failed: %v %s", runErr, strings.TrimSpace(stderr.String()))
	}
	if !json.Valid(answer) {
		return nil, errors.New("the canvas program answered something that is not JSON")
	}
	return json.RawMessage(answer), nil
}

// limited is a buffer that stops taking bytes past maxAnswer.
type limited struct {
	buf  bytes.Buffer
	over bool
}

func (l *limited) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > maxAnswer {
		l.over = true
		return 0, errors.New("answer too large")
	}
	return l.buf.Write(p)
}
