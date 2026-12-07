package headless

import (
	"context"
	"fmt"
	"os/exec"
	"time"

	"github.com/Agent-Field/codeaf/internal/processgroup"
)

// Limits bound one browser launch. A zero field is the default's.
type Limits struct {
	// Wall is the longest the browser may run, start to finish.
	Wall time.Duration
	// MemoryBytes is the most resident memory its whole process group may
	// hold at once.
	MemoryBytes int64
}

// DefaultLimits are a step's: a page to load, draw and measure, and no more.
var DefaultLimits = Limits{Wall: 60 * time.Second, MemoryBytes: 2 << 30}

// memoryEvery is how often the group's resident memory is read.
const memoryEvery = 100 * time.Millisecond

func (l Limits) orDefault() Limits {
	if l.Wall <= 0 {
		l.Wall = DefaultLimits.Wall
	}
	if l.MemoryBytes <= 0 {
		l.MemoryBytes = DefaultLimits.MemoryBytes
	}
	return l
}

// Ended is how a bounded launch ended.
type Ended struct {
	Limits Limits
	// TimedOut and OverMemory say which limit stopped it; neither is set
	// when it ended on its own.
	TimedOut   bool
	OverMemory bool
	// Peak is the most resident memory the group was seen to hold.
	Peak int64
	// Err is the launch's own ending: nil on a clean exit.
	Err error
}

// Error says the ending in one line, or "" for a clean exit inside the limits.
func (e Ended) Error() string {
	switch {
	case e.TimedOut:
		return fmt.Sprintf("the browser was stopped after %s (its wall-time limit)", e.Limits.Wall)
	case e.OverMemory:
		return fmt.Sprintf("the browser was stopped at %d MB of memory (its limit is %d MB)", e.Peak>>20, e.Limits.MemoryBytes>>20)
	case e.Err != nil:
		return e.Err.Error()
	}
	return ""
}

// Run starts cmd in a process group of its own and waits for it inside lim.
// Past its wall time, past its memory, or when ctx ends, the whole group is
// killed. cmd must not have been started.
func Run(ctx context.Context, cmd *exec.Cmd, lim Limits) Ended {
	b, err := Start(cmd, lim)
	if err != nil {
		return Ended{Limits: lim.orDefault(), Err: err}
	}
	return b.Wait(ctx)
}

// Bounded is a started launch whose limits [Bounded.Wait] keeps.
type Bounded struct {
	cmd     *exec.Cmd
	lim     Limits
	started time.Time
	done    chan error
}

// Start starts cmd in a process group of its own; its wall time runs from now.
func Start(cmd *exec.Cmd, lim Limits) (*Bounded, error) {
	processgroup.Configure(cmd)
	// A child that escaped the group may hold an output pipe open.
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	b := &Bounded{cmd: cmd, lim: lim.orDefault(), started: time.Now(), done: make(chan error, 1)}
	go func() { b.done <- cmd.Wait() }()
	return b, nil
}

// Wait waits for the launch inside its limits, killing its whole group when a
// limit is reached or ctx ends.
func (b *Bounded) Wait(ctx context.Context) Ended {
	end := Ended{Limits: b.lim}
	pgid := b.cmd.Process.Pid
	wall := time.NewTimer(b.lim.Wall - time.Since(b.started))
	defer wall.Stop()
	tick := time.NewTicker(memoryEvery)
	defer tick.Stop()
	stop := func() {
		_ = processgroup.Kill(pgid)
		end.Err = <-b.done
	}
	for {
		select {
		case err := <-b.done:
			end.Err = err
			// Whatever it left behind in its group ends with it.
			_ = processgroup.Kill(pgid)
			return end
		case <-wall.C:
			end.TimedOut = true
			stop()
			return end
		case <-ctx.Done():
			stop()
			if end.Err == nil {
				end.Err = ctx.Err()
			}
			return end
		case <-tick.C:
			used := groupResident(pgid)
			end.Peak = max(end.Peak, used)
			if used > b.lim.MemoryBytes {
				end.OverMemory = true
				stop()
				return end
			}
		}
	}
}
