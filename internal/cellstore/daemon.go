package cellstore

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/guard"
)

// wireVersion is the daemon protocol's V; every message carries it (L11).
const wireVersion = 1

// Daemon is the Transport that talks to the engine's long-lived process over
// its unix socket, starting it on first use. One dial per verb: the daemon,
// not the connection, is what stays warm.
type Daemon struct {
	Socket string
	// Binary is the engine to start the daemon from; empty means the
	// configured or embedded one.
	Binary string
}

var _ Transport = Daemon{}

type wireRequest struct {
	V      int             `json:"V"`
	ID     uint64          `json:"id"`
	Verb   string          `json:"verb"`
	Target *wireTarget     `json:"target,omitempty"`
	Args   json.RawMessage `json:"args"`
}

type wireTarget struct {
	Timeline string `json:"timeline,omitempty"`
	DataDir  string `json:"data_dir"`
	Tree     string `json:"tree"`
	CellDir  string `json:"cell_dir,omitempty"`
}

type wireResponse struct {
	ID  uint64          `json:"id"`
	Ok  json.RawMessage `json:"ok"`
	Err string          `json:"err"`
}

var nextID atomic.Uint64

// Do implements Transport. A connection or health failure is ErrUnavailable.
// An interrupted operation answer is surfaced because the engine may already
// have completed the writes; a fallback must never replay that request (C28).
func (d Daemon) Do(ctx context.Context, t Target, op Op) ([]byte, error) {
	// Join daemon starts before an explicit owner stop takes its child list.
	// A queued durability retry must not start a replacement after that stop.
	if err := daemonLifecycle.Acquire(ctx, 1); err != nil {
		return nil, err
	}
	generation, owned := ctx.Value(daemonOwnerKey{}).(uint64)
	if owned && generation < recorderFence.Load() {
		daemonLifecycle.Release(1)
		return nil, errDaemonStopped
	}
	var stopped *stoppedDaemon
	if value, ok := stoppedDaemons.Load(d.Socket); ok {
		stopped = value.(*stoppedDaemon)
		if (owned && generation < stopped.generation) || (op.Verb() == "sync" && !stopped.resumed.Load()) {
			daemonLifecycle.Release(1)
			return nil, errDaemonStopped
		}
	}
	conn, err := d.connect(ctx)
	if err == nil && op.Verb() != "sync" && stopped != nil {
		// Only a new owner or a direct foreground request can resume saving.
		// Keep the generation so old captures remain refused after reuse.
		stopped.resumed.Store(true)
	}
	daemonLifecycle.Release(1)
	if err != nil {
		return nil, unavailable(err)
	}
	pending := false
	defer func() {
		if !pending {
			_ = conn.Close()
		}
	}()
	// The watch on ctx starts before the health check, so a cancelled take
	// frees a check that is waiting on a daemon that never answers.
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := d.verify(conn); err != nil {
		return nil, unavailable(err)
	}
	// Once a request can write, cancellation must not release its store gate:
	// closing the connection does not stop the daemon's already-running seal.
	stop()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	release, err := lockStoreOperation(ctx, t.DataDir)
	if err != nil {
		return nil, err
	}
	type answer struct {
		response wireResponse
		err      error
	}
	done := make(chan answer, 1)
	finished := make(chan struct{})
	req := newRequest(t, op)
	pending = true
	guard.Go("saving engine operation", func() {
		defer release()
		defer conn.Close()
		defer close(finished)
		response, err := exchange(conn, req)
		done <- answer{response, err}
	})
	var response wireResponse
	select {
	case result := <-done:
		response, err = result.response, result.err
	case <-ctx.Done():
		// The gate stays held while a cancelled request may still be writing,
		// but never forever: a daemon that has not answered within the grace is
		// treated as hung, and closing its connection frees the store for every
		// other save, which would otherwise wait on it until this process exits.
		wait := abandonedOperationGrace
		guard.Go("abandoned engine operation", func() {
			grace := time.NewTimer(wait)
			defer grace.Stop()
			select {
			case <-finished:
			case <-grace.C:
				_ = conn.Close()
			}
		})
		return nil, fmt.Errorf("engine %s answer interrupted: %w", op.Verb(), ctx.Err())
	}
	if err != nil {
		// The engine may have completed its writes before the answer was lost.
		// Replaying a mutation through a fallback would cross C28's no-repeat boundary.
		return nil, fmt.Errorf("engine %s answer interrupted: %w", op.Verb(), err)
	}
	if response.Err != "" {
		return nil, classifyStoreBusyError(t.DataDir, d.Socket, fmt.Errorf("engine %s: %s", op.Verb(), response.Err))
	}
	return response.Ok, nil
}

// verify is the once-per-dial check that the daemon behind the socket is this
// engine and not a stale one from before an upgrade: any other identity is
// treated as no daemon at all, so the caller falls back to spawning. It only
// checks when the engine's name is known (d.Binary set).
//
// A DAEMON WHOSE ENGINE FILE WAS REPLACED OR REMOVED WHILE IT RAN IS STILL THIS
// ENGINE. Linux reads the path of a running program whose file is gone as
// "<path> (deleted)", and the daemon names itself from that path, so the same
// build answered `furrow-0.3.6-<stamp> (deleted)` to a health check that wants
// `furrow-0.3.6-<stamp>` and the final seal of a chat was refused (#3018). The
// stamp in the name is a hash of the embedded engine, so the name and the suffix
// together say the daemon runs exactly the code the file of that name holds. A
// seal and a sync never fall back to a spawn (see [Spawn.Do]), so refusing it
// ended the quit with "codeaf could not save this chat".
func (d Daemon) verify(conn net.Conn) error {
	if d.Binary == "" {
		return nil
	}
	_ = conn.SetDeadline(time.Now().Add(healthWait))
	response, err := exchange(conn, wireRequest{V: wireVersion, ID: nextID.Add(1), Verb: "health"})
	_ = conn.SetDeadline(time.Time{}) // the verb itself may take as long as it needs
	if err != nil {
		return err
	}
	var health struct{ Engine string }
	_ = json.Unmarshal(response.Ok, &health)
	// The exact name stays accepted on its own, so a file whose name really ends
	// in the suffix still matches the daemon started from it.
	if want := filepath.Base(d.Binary); health.Engine != want && health.Engine != want+deletedExecutable {
		return fmt.Errorf("daemon is engine %q, want %q", health.Engine, want)
	}
	return nil
}

// deletedExecutable is what Linux appends to the path of a running program whose
// file was deleted or replaced (/proc/<pid>/exe).
const deletedExecutable = " (deleted)"

// healthWait is how long a daemon has to answer the health check. The check is
// one line each way on a local socket, so a daemon that takes longer is wedged;
// it is then treated as no daemon and the verb falls back to a spawned engine,
// where without this bound a caller with no deadline of its own waited for ever.
var healthWait = 5 * time.Second

// abandonedOperationGrace is how long a cancelled request keeps its store gate
// waiting for the daemon's answer. It is long enough for any real seal to land,
// so the first-pack race stays closed, and short enough that one hung daemon
// cannot wedge a chat's saving for the rest of the session.
var abandonedOperationGrace = 2 * time.Minute

// Stop asks the daemon to finish what it is doing and exit. A daemon that is
// not running is already stopped.
func (d Daemon) Stop(ctx context.Context) error {
	if err := daemonLifecycle.Acquire(ctx, daemonStopWeight); err != nil {
		return err
	}
	defer daemonLifecycle.Release(daemonStopWeight)
	stoppedDaemons.Store(d.Socket, &stoppedDaemon{generation: daemonClock.Add(1)})
	conn, err := dial(ctx, d.Socket)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
		defer stop()
		_, err = exchange(conn, wireRequest{V: wireVersion, ID: nextID.Add(1), Verb: "shutdown"})
		_ = conn.Close()
		if err != nil {
			return err
		}
	}
	// The shutdown answer precedes the engine's final flush. Closing the control
	// connection first lets its handler finish; only process exit releases every
	// retained store handle, especially on native Windows (U1/U4).
	if owned, ok := daemonExits.Load(d.Socket); ok {
		select {
		case <-owned.(<-chan struct{}):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func unavailable(err error) error { return fmt.Errorf("%w: %w", ErrUnavailable, err) }

func newRequest(t Target, op Op) wireRequest {
	args, _ := json.Marshal(op) // an Op is plain data
	return wireRequest{
		V: wireVersion, ID: nextID.Add(1), Verb: op.Verb(), Args: args,
		Target: &wireTarget{DataDir: t.DataDir, Tree: t.Tree, CellDir: t.CellDir, Timeline: t.Timeline},
	}
}

// exchange sends one request and reads its answer.
func exchange(conn net.Conn, req wireRequest) (wireResponse, error) {
	line, err := json.Marshal(req)
	if err != nil {
		return wireResponse{}, err
	}
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return wireResponse{}, err
	}
	reply, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return wireResponse{}, err
	}
	var response wireResponse
	if err := json.Unmarshal(reply, &response); err != nil {
		return wireResponse{}, err
	}
	if response.ID != req.ID {
		return wireResponse{}, fmt.Errorf("answer %d is not for request %d", response.ID, req.ID)
	}
	return response, nil
}

// connect dials the daemon, starting it when nothing listens.
func (d Daemon) connect(ctx context.Context) (net.Conn, error) {
	if d.Socket == "" {
		return nil, fmt.Errorf("no private saving-engine socket directory fits the address limit")
	}
	if err := validateSocket(d.Socket); err != nil {
		return nil, err
	}
	if conn, err := dial(ctx, d.Socket); err == nil {
		return conn, nil
	}
	return startAndDial(ctx, d)
}

func dial(ctx context.Context, socket string) (net.Conn, error) {
	if err := validateSocket(socket); err != nil {
		return nil, err
	}
	var dialer net.Dialer
	return dialer.DialContext(ctx, "unix", socket)
}
