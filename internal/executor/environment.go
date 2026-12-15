package executor

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/processgroup"
)

// WithEnvironment routes conventional scratch/cache variables per seat. This is
// process configuration, not filesystem containment: a command can override it.
// Unspecified variables, including HOME, retain the caller's environment.
func WithEnvironment(seat Seat, environment []string) Seat {
	if len(environment) == 0 {
		return seat
	}
	return environmentSeat{Seat: seat, environment: slices.Clone(environment)}
}

// WithFactoryStepEnvironment marks the one layer that belongs to the step
// even when opening its conversation selects a different cell.
func WithFactoryStepEnvironment(seat Seat, environment []string) Seat {
	return environmentSeat{Seat: seat, environment: slices.Clone(environment), factoryStep: true}
}

// ReapplyFactoryStepEnvironment keeps only the step's own layer. The selected
// seat supplies all ownership checks and the parent seat is discarded.
func ReapplyFactoryStepEnvironment(previous, selected Seat) Seat {
	step, ok := previous.(environmentSeat)
	if !ok || !step.factoryStep {
		return selected
	}
	if selected == nil {
		selected = Host
	}
	step.Seat = selected
	return step
}

type environmentSeat struct {
	Seat
	environment []string
	factoryStep bool
}

func (s environmentSeat) In(dir string) Runner {
	return environmentRunner{Runner: s.Seat.In(dir), environment: s.environment}
}
func (s environmentSeat) ForSetup() Seat                  { return WithEnvironment(ForSetup(s.Seat), s.environment) }
func (s environmentSeat) NoteModelCall(call ModelCall)    { NoteModelCall(s.Seat, call) }
func (s environmentSeat) Interrupted() Interrupted        { return InterruptedOn(s.Seat) }
func (s environmentSeat) Settle(ctx context.Context)      { Settle(ctx, s.Seat) }
func (s environmentSeat) Drain(ctx context.Context) error { return Drain(ctx, s.Seat) }
func (s environmentSeat) capturesBeneath() bool           { return Captures(s.Seat) }

// CheckWork keeps the ownership gate beneath answering user admission.
func (s environmentSeat) CheckWork() error { return CheckWork(s.Seat) }

func (s environmentSeat) CheckPreparedWork() error { return CheckPreparedWork(s.Seat) }

type environmentRunner struct {
	Runner
	environment []string
}

func (r environmentRunner) Exec(ctx context.Context, request ExecRequest, output func(Chunk)) (ExecResult, error) {
	request.Env = mergeEnvironment(request.Env, r.environment)
	return r.Runner.Exec(ctx, request, output)
}
func (r environmentRunner) Command(ctx context.Context, request ExecRequest) (*exec.Cmd, error) {
	request.Env = mergeEnvironment(request.Env, r.environment)
	return r.Runner.Command(ctx, request)
}
func mergeEnvironment(base, extra []string) []string {
	if base == nil {
		base = os.Environ()
	}
	result := make([]string, 0, len(base)+len(extra))
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		replaced := false
		for _, replacement := range extra {
			name, _, _ := strings.Cut(replacement, "=")
			if key == name {
				replaced = true
				break
			}
		}
		if !replaced {
			result = append(result, entry)
		}
	}
	return append(result, extra...)
}

func (s environmentSeat) CheckSettingsWork() error { return CheckSettingsWork(s.Seat) }

// SeatEnvironment is every variable the seat's [WithEnvironment] layers add to
// a command, outermost first. A name set twice reaches the command with the
// innermost layer's value, but both entries are listed: an agent built inside
// another runs with its parent's marker and owns its own as well.
func SeatEnvironment(seat Seat) []string {
	var out []string
	for seat != nil {
		switch s := seat.(type) {
		case environmentSeat:
			out = append(out, s.environment...)
			seat = s.Seat
		case fenceSeat:
			seat = s.Seat
		case gated:
			seat = s.Seat
		default:
			return out
		}
	}
	return out
}

// AgentMarkers is what marks the processes a tool loop with no session gate
// started (the senior-dev delegate, the exec toolbox): the marker entries of
// its seat, and the run marker a delegate program was launched with. The
// process's other markers are not its own: an engine started from inside a
// marked tree would otherwise own every process that tree holds.
func AgentMarkers(ctx context.Context) []string {
	owned := processgroup.OwnershipMarkers(SeatEnvironment(For(ctx)))
	if run := env.Get(processgroup.RunMarkerEnv); run != "" {
		owned = append(owned, processgroup.RunMarkerEnv+"="+run)
	}
	return owned
}
