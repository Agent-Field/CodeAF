package executor

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"time"
)

// Runner is what a tool site needs from its seat: buffered or streamed calls
// through Exec, and an unstarted command through Command for a process whose
// lifetime the site owns.
type Runner interface {
	Executor
	Command(ctx context.Context, req ExecRequest) (*exec.Cmd, error)
}

var _ Runner = Local{}

// Seat is the executor a session owns. Tools ask it for a Runner rooted at the
// directory they work in; the class, and whatever records the work, belong to
// the seat and never to the site.
type Seat interface {
	In(dir string) Runner
	// Around runs one tool call (docs/ARCHITECTURE.md 4.3: the boundary the
	// tree is sealed at) and hands run's output and verdict to whatever keeps
	// the record. The tool's own result is run's business; the error is only
	// ever the seat's, and means the call was not run.
	Around(ctx context.Context, call Call, run func() (output []byte, failed bool)) error
}

// Call is one tool call as the seat is told of it.
type Call struct {
	Tool string
	Args []byte
	// Changed is the workspace-relative paths the call is known to change; nil
	// means unknown, and the whole tree is then looked at.
	Changed []string
	// Spawns, when set, is told of every process group the tool starts for the
	// call, so a record of the call can name what to end if the harness dies
	// while it runs. Nil is a call nobody follows.
	Spawns *Spawns
	// Deferred asks the seat to record the call and leave the seal to a later
	// [Settler.Settle], because the caller still has to write the call's result
	// into the transcript and a seal taken before that carries a call whose work
	// is present and whose result is absent. A caller that sets it owes the Settle.
	Deferred bool
}

// Settler is a seat that can hold a call's seal back until its caller says the
// call's result is written down.
type Settler interface {
	// Settle seals whatever calls were recorded as Deferred, and the transcript
	// lines written since the last seal, when there are any. It never fails the
	// caller: a seal that did not hold is reported to the seat's own watch and
	// rides the next one.
	Settle(ctx context.Context)
}

// Settle is the seat's [Settler.Settle]. A seat that keeps no record has nothing
// to settle, the way ForSetup leaves a seat that cannot tell setup apart.
func Settle(ctx context.Context, s Seat) {
	if settler, ok := s.(Settler); ok {
		settler.Settle(ctx)
	}
}

type stepKey struct{}

// Stepping reports whether this settle ends a tool batch whose result lines
// are written, rather than a turn or a boundary that must force a save.
func Stepping(ctx context.Context) bool {
	stepping, _ := ctx.Value(stepKey{}).(bool)
	return stepping
}

// SettleStep lets a recording seat choose its saving cadence after a tool
// batch. The marker follows the existing Settle path through seat wrappers;
// ordinary Settle callers still force their boundary.
func SettleStep(ctx context.Context, s Seat) {
	Settle(context.WithValue(ctx, stepKey{}, true), s)
}

// Drainer waits for any pipelined captures before the session gives up its files.
type Drainer interface{ Drain(context.Context) error }

// DrainWithin is the shared bound for saving a chat and waiting for its save.
// The recorder and process exit must not disagree about how long is allowed.
const DrainWithin = 30 * time.Second

// Drain settles the final transcript and waits for its capture, when present.
func Drain(ctx context.Context, s Seat) error {
	if d, ok := s.(Drainer); ok {
		return d.Drain(ctx)
	}
	Settle(ctx, s)
	return nil
}

// Captures reports whether s waits for a transcript capture when drained.
//
// A wrapper forwards Drain whatever lies beneath it, so its method set says
// nothing; each forwarding wrapper answers for the seat it wraps instead
// (7ca166b797 put an environment wrapper on every agent's seat, and a close
// that asked the wrapper waited on every conversation's workers).
func Captures(s Seat) bool {
	if w, ok := s.(captureForwarder); ok {
		return w.capturesBeneath()
	}
	_, ok := s.(Drainer)
	return ok
}

// captureForwarder is a wrapper whose Drain only forwards to the seat beneath.
type captureForwarder interface{ capturesBeneath() bool }

type deferKey struct{}

// Deferring returns a context whose tool calls ask their seat to defer the
// seal. The turn loop uses it for the batch whose results it writes itself.
func Deferring(ctx context.Context) context.Context {
	return context.WithValue(ctx, deferKey{}, true)
}

// Deferred reports whether ctx came from [Deferring].
func Deferred(ctx context.Context) bool {
	deferred, _ := ctx.Value(deferKey{}).(bool)
	return deferred
}

// Stance is a seat that runs every call under one declared class and records
// none of them. Setup makes every call one of a setup turn (network open,
// external); Observer, when set, sees each call that ran to a result.
type Stance struct {
	Class    Class
	Setup    bool
	Observer Observer
	Secrets  SecretSource // added to every process's environment; nil adds none
}

// In implements Seat.
func (s Stance) In(dir string) Runner {
	return Local{Root: dir, Class: s.Class, Jail: DefaultJail(), Setup: s.Setup, Observer: s.Observer, Secrets: s.Secrets}
}

// FencedSeat is the seat an unattended agent's commands run on when it has no
// seat of its own: the host's, with the fence f around every call. A nil
// fence (the person turned it off) is [Host].
func FencedSeat(f *Fence) Seat { return WithFence(Host, f) }

// WithFence is seat with the fence f stamped on every call it runs, so the
// fence holds whichever seat a session sits on: the host's, or a cell's that
// records and seals each call. A host-bound workspace's calls become [Fenced];
// a sandboxed one keeps its own jail. A nil fence, or a seat already fenced,
// is the seat as it was.
func WithFence(seat Seat, f *Fence) Seat {
	if f == nil || FenceOf(seat) != nil {
		return seat
	}
	return fenceSeat{Seat: seat, fence: f}
}

type fenceSeat struct {
	Seat
	fence *Fence
}

func (s fenceSeat) In(dir string) Runner {
	return fenceRunner{Runner: s.Seat.In(dir), fence: s.fence}
}
func (s fenceSeat) ForSetup() Seat                  { return fenceSeat{Seat: ForSetup(s.Seat), fence: s.fence} }
func (s fenceSeat) NoteModelCall(call ModelCall)    { NoteModelCall(s.Seat, call) }
func (s fenceSeat) Interrupted() Interrupted        { return InterruptedOn(s.Seat) }
func (s fenceSeat) Settle(ctx context.Context)      { Settle(ctx, s.Seat) }
func (s fenceSeat) Drain(ctx context.Context) error { return Drain(ctx, s.Seat) }
func (s fenceSeat) capturesBeneath() bool           { return Captures(s.Seat) }
func (s fenceSeat) CheckWork() error                { return CheckWork(s.Seat) }

type fenceRunner struct {
	Runner
	fence *Fence
}

func (r fenceRunner) Exec(ctx context.Context, req ExecRequest, output func(Chunk)) (ExecResult, error) {
	req.Fence = r.fence
	return r.Runner.Exec(ctx, req, output)
}
func (r fenceRunner) Command(ctx context.Context, req ExecRequest) (*exec.Cmd, error) {
	req.Fence = r.fence
	return r.Runner.Command(ctx, req)
}

// FenceOf is the fence a seat stamps on its calls, nil when it stamps none.
func FenceOf(s Seat) *Fence {
	switch seat := s.(type) {
	case fenceSeat:
		return seat.fence
	case environmentSeat:
		return FenceOf(seat.Seat)
	case gated:
		return FenceOf(seat.Seat)
	}
	return nil
}

// ForSetup is the same stance for a setup turn's calls.
func (s Stance) ForSetup() Seat {
	s.Setup = true
	return s
}

// SetupSeat is a seat that can run a setup turn's calls.
type SetupSeat interface {
	Seat
	ForSetup() Seat
}

// ForSetup is the seat a setup turn's calls run on. A seat that cannot tell a
// setup call apart is returned as it is.
func ForSetup(s Seat) Seat {
	if setup, ok := s.(SetupSeat); ok {
		return setup.ForSetup()
	}
	return s
}

// Around implements Seat: a stance keeps no record, so the call just runs.
func (Stance) Around(_ context.Context, _ Call, run func() ([]byte, bool)) error {
	run()
	return nil
}

// Host is the seat of work that belongs to no session (plumbing outside a chat,
// and every session while cells are off): unjailed, network open, unrecorded.
// A site that means this says so by name.
var Host Seat = Stance{Class: HostBound}

type seatKey struct{}

// With returns a context whose tool calls run on seat.
func With(ctx context.Context, seat Seat) context.Context {
	if seat == nil {
		return ctx
	}
	return context.WithValue(ctx, seatKey{}, seat)
}

// Seated reports whether ctx carries a seat of its own. It answers false for a
// context [For] would answer with the refusing seat or a test binary's fallback,
// because neither is a session's: a door that starts session work from a context
// nobody seated asks this before it seats it.
func Seated(ctx context.Context) bool {
	_, ok := ctx.Value(seatKey{}).(Seat)
	return ok
}

// ErrNoSeat is what a tool call answers when its context carries no session.
// Work that belongs to no session says so with [Host]; a tool call that lost
// its session is a bug, and running it unjailed on the host would hide it.
var ErrNoSeat = errors.New("executor: this call carries no session seat")

// For is the seat of the session whose call ctx belongs to. A context that
// carries none gets a seat that refuses every call with [ErrNoSeat].
func For(ctx context.Context) Seat {
	if seat, ok := ctx.Value(seatKey{}).(Seat); ok {
		return seat
	}
	if testSeat != nil {
		return testSeat
	}
	return unseated{}
}

// testSeat is what a test binary that runs tools without a session says its
// calls run on. It is set by internal/executor/executortest and nowhere else
// (law_test.go), so no production binary has it.
var testSeat Seat

// UseInTests names the seat a test binary's seatless calls run on. Only
// executortest may call it.
func UseInTests(seat Seat) { testSeat = seat }

type unseated struct{ Stance }

// ForSetup implements SetupSeat: a session that was lost stays lost in a setup
// turn, so a promoted Stance form never lets its calls run.
func (u unseated) ForSetup() Seat { return u }

// In implements Seat.
func (unseated) In(string) Runner { return refused{} }

type refused struct{ Local }

// Exec implements Executor.
func (refused) Exec(context.Context, ExecRequest, func(Chunk)) (ExecResult, error) {
	return ExecResult{}, ErrNoSeat
}

// Command implements Runner.
func (refused) Command(context.Context, ExecRequest) (*exec.Cmd, error) { return nil, ErrNoSeat }

// Spawns is where one tool call reports the process groups it starts. The call
// owns the process (a shell tool starts it through Command), so only the tool
// knows the moment it exists; the record around the call listens here.
type Spawns struct {
	mu     sync.Mutex
	on     func(pgid int)
	groups []int
}

type spawnsKey struct{}

// WithSpawns returns a context whose tool calls report into the Spawns handed
// back, which the caller puts on the [Call] it gives the seat.
func WithSpawns(ctx context.Context) (context.Context, *Spawns) {
	s := &Spawns{}
	return context.WithValue(ctx, spawnsKey{}, s), s
}

// Groups is every process group the call has started so far, in order. It is
// what lets the record around a finished call ask which of them outlived it.
func (s *Spawns) Groups() []int {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int(nil), s.groups...)
}

// Watch sets who is told of each group. A nil Spawns hears nobody.
func (s *Spawns) Watch(on func(pgid int)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on = on
}

// Spawned is a tool's word that it started the process group pgid for the call
// ctx belongs to. A context with no call to tell makes it a no-op.
func Spawned(ctx context.Context, pgid int) {
	s, _ := ctx.Value(spawnsKey{}).(*Spawns)
	if s == nil {
		return
	}
	s.mu.Lock()
	on := s.on
	s.groups = append(s.groups, pgid)
	s.mu.Unlock()
	if on != nil {
		on(pgid)
	}
}

// Interrupted is what a crash left unfinished on a seat: calls that began and
// never ended. Lines are for the person, Note is for the model's next turn, and
// Close is said once both were told, so the calls stop counting as open.
type Interrupted interface {
	Lines() []string
	Note() string
	Close() error
}

// Interruptible is a seat that can name what a crash left behind.
type Interruptible interface {
	Interrupted() Interrupted
}

// InterruptedOn is what the seat's last run left unfinished, and nil for a seat
// that keeps no record.
func InterruptedOn(s Seat) Interrupted {
	if i, ok := s.(Interruptible); ok {
		return i.Interrupted()
	}
	return nil
}
