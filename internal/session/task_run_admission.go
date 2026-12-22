package session

import "github.com/Agent-Field/codeaf/internal/router"

// A request waiting for the start lock belongs to the admission epoch in which
// it arrived. A later explicit Submit cannot revive a request cut by Stop.
// runRoadAdmissionEpoch admits a start onto the run road, as
// beltAdmissionEpoch does, and refuses one for a conversation kept off this
// computer (tools_off_computer.go). Every door into the road refuses such a
// conversation first; this stands for a road that forgets, before a store is
// seeded or a copy cut, because the worker it would start is built fresh,
// with a shell. Landing and resolving what already ran admit through
// beltAdmissionEpoch alone, so they stay open.
func (a *Agent) runRoadAdmissionEpoch() (uint64, error) {
	if err := a.config.offComputerWork(); err != nil {
		return 0, err
	}
	return a.beltAdmissionEpoch()
}

func (a *Agent) beltAdmissionEpoch() (uint64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.journalClosing {
		return 0, errAgentClosed
	}
	if a.workStopped {
		return 0, errWorkStopping
	}
	return a.workEpoch, nil
}
func (a *Agent) checkBeltAdmission(epoch uint64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.journalClosing {
		return errAgentClosed
	}
	if a.workStopped || a.workEpoch != epoch {
		return errWorkStopping
	}
	return nil
}

// This is the last cancellable boundary before the existing atomic home merge.
// A stop that won earlier keeps the isolated copy. Once homecoming has begun,
// its actual receipt must survive; Stop only suppresses subsequent model work.
func (a *Agent) beginBeltHomecoming(run *beltRun) bool {
	a.beltMu.Lock()
	defer a.beltMu.Unlock()
	if run.stopped {
		return false
	}
	run.bringingHome = true
	return true
}
func (a *Agent) beltRunQuiet(run *beltRun) bool {
	a.beltMu.Lock()
	defer a.beltMu.Unlock()
	return run.quiet
}
func (a *Agent) settleBeltStopIfNeeded(run *beltRun, summary RunSummary) bool {
	// A remote stop still needs its partial result. A closed watch or failed
	// transfer cannot retire the untouched local copy as though it came back.
	if run.remoteEngine != nil && summary.KeepCopy {
		return false
	}
	if stopped, why := a.beltRunStopped(run); stopped {
		a.settleStoppedBeltRun(run, why, summary.Cut)
		a.settleTaskCrew(run.row, router.CrewStopped, summary.USD)
		return true
	}
	return false
}
