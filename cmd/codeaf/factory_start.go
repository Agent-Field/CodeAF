package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── `factory_start`: THE MANAGER STARTS ITS RUN WHEN THE PERSON SAYS SO ──────
//
// The manager's brief says it starts the run when asked, and until this door
// it had no way to: on the owner's run of 2026-10-09 the person said `start`
// and the manager spent ten tool calls reading the manual and the source
// before telling them to press ▶ run. The door is the floor's own control,
// the one the top bar's button sends, reached from the manager's chat:
//
//   - an item that never ran (or was dismissed) is launched ([factory.Seam.Launch])
//     with its steps as they stand, as the button launches it;
//   - a paused run goes on with the same step in the same chat ([factory.Seam.Hold]);
//   - a run held at an approve step goes past it ([factory.Seam.Answer] with
//     yes), which outside Auto needs the person's own word in the turn
//     ([seamRunDoor.StartRun]), unless a rule holds the plan for the person;
//   - anything else (a running item, a queued one, a question that is not an
//     approve step, a run that is over) changes nothing and says why.
//
// THE RUNNER'S DOORS ARE THE LEASE'S ([factoryRunnerDoors]): a start queues
// the job for the worker that pulls it, and the rest reach that worker
// through its lease.

// The lines `factory_start` answers, said once so the manual and the tests
// quote the same words.
const (
	sayStartLaunched  = "%s started"
	sayStartResumed   = "%s resumed"
	sayStartContinued = "%s went past %s"
	sayStartRunning   = "%s is already running"
	sayStartQueued    = "%s is queued · waiting for an available execution slot. Change Jobs at once in Settings → Organizations → Your computers."
	sayStartRuleHold  = "%s waits on the person · a rule asks first: %s. Only they can approve it, on the job"
	sayStartApprover  = "%s waits on %s, whom the pipeline names to approve it. Only they can, on the job"
)

// startItem starts, resumes or continues the run of item it on st. ITS LAUNCH
// IS THE HEADER'S: the same checkout door over the same token
// ([factoryCheckouts]), so a job the runner will clone starts from the chat as
// it does from the button, and one that cannot be cloned is refused in the
// same sentence.
func startItem(st *store.Store, workspace, profileDir string, it factory.Item) (string, error) {
	dirs := factoryRepoDirs(st, workspace)
	seam := factoryCheckouts(factory.LocalSeam(st, time.Now(), factoryRunnerDoors(st), factoryPipelineOption(st), factory.WithRepoDirs(dirs)), st, dirs, factoryTokenOf(factoryProfile(profileDir)))
	if err := factory.CheckPersonStop(it); err != nil {
		return "", err
	}
	ref := it.Ref()
	switch it.State {
	case factory.StateLanded:
		return "", fmt.Errorf("%s has landed · its proof waits for the person's approval", ref)
	case factory.StateShipped:
		return "", fmt.Errorf("%s has shipped · its run is over", ref)
	case factory.StateNeedsYou:
		if it.QKind != factory.QKindApprove {
			return "", fmt.Errorf("%s waits on a question, not an approve step · answer it, or ask the person", ref)
		}
		// A PLAN A RULE HOLDS IS THE PERSON'S TO APPROVE ([factory.Item.RuleHold]):
		// they said to be asked, so the manager's word is not theirs.
		if it.RuleHold != "" {
			return "", fmt.Errorf(sayStartRuleHold, ref, it.RuleHold)
		}
		// AN APPROVAL THAT NAMES SOMEONE ELSE IS THEIRS ([factory.NamesOtherApprover]).
		if factory.NamesOtherApprover(it) {
			return "", fmt.Errorf(sayStartApprover, ref, factory.WaitingApprover(it))
		}
		if seam.Answer == nil {
			return "", errors.New("this window cannot reach the factory's runner")
		}
		if err := seam.Answer(it.ID, true, ""); err != nil {
			return "", err
		}
		return fmt.Sprintf(sayStartContinued, ref, heldStep(it)), nil
	case factory.StateRunning, factory.StateQueued:
		if it.Stream != nil && it.Stream.Paused {
			hold := seam.Hold
			if hold == nil && seam.Pause != nil {
				hold = func(id int, _ bool) error { return seam.Pause(id) }
			}
			if hold == nil {
				return "", errors.New("this window cannot reach the factory's runner")
			}
			if err := hold(it.ID, false); err != nil {
				return "", err
			}
			return fmt.Sprintf(sayStartResumed, ref), nil
		}
		if it.State == factory.StateQueued {
			if wait := serve.QueuedWait(st, it, time.Now()); wait != "" {
				return ref + " is queued. " + wait, nil
			}
			return fmt.Sprintf(sayStartQueued, ref), nil
		}
		return fmt.Sprintf(sayStartRunning, ref), nil
	}
	if seam.Launch == nil {
		return "", errors.New("this window cannot reach the factory's runner")
	}
	if err := seam.Launch(it.ID); err != nil {
		return "", err
	}
	// The manager's start is kept on the job as the manager's; its chat does
	// not name the person whose word it acted on.
	_ = st.Update(it.ID, func(cur *factory.Item) error {
		factory.StampStart(cur, "", factory.StartByManager, time.Now())
		return nil
	})
	return fmt.Sprintf(sayStartLaunched, ref), nil
}

// heldStep is the name of the approve step item it is held at, "the approve
// step" when the stream does not say.
func heldStep(it factory.Item) string {
	if it.Stream != nil {
		for _, ph := range it.Stream.Phases {
			if ph.State == factory.PhaseWaiting && strings.TrimSpace(ph.Name) != "" {
				return ph.Name
			}
		}
	}
	return "the approve step"
}

// StartRun is `factory_start` for the conversation that asks: the item it
// manages, started, resumed or continued. said is the person's own words in
// the running turn.
//
// GOING PAST AN APPROVE STEP IS HELD TO THE AUTHORITY TABLE
// ([factory.ManagerMay]): outside Auto it is the person's, so it is refused on
// a turn they did not speak in, and in Auto the manager does not pass a step
// only a person passes. A launch and a resume approve nothing and are not
// held.
func (d seamRunDoor) StartRun(_ context.Context, conversation, said string) (string, error) {
	it, err := d.managed(conversation)
	if err != nil {
		return "", err
	}
	if it.State == factory.StateNeedsYou && it.QKind == factory.QKindApprove && !factory.StoppedByPerson(it) {
		if err := factory.ManagerMay(it, factory.ManagerPassStep, strings.TrimSpace(said) != ""); err != nil {
			return "", err
		}
	}
	return startItem(d.st, d.workspace, d.profileDir, it)
}

// Manages says whether conversation is the manager of an item on the floor.
func (d seamRunDoor) Manages(conversation string) bool {
	_, err := d.managed(conversation)
	return err == nil
}
