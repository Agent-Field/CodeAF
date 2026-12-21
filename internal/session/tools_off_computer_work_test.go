package session

// A CONVERSATION KEPT OFF THIS COMPUTER STARTS NO WORK HERE BY ANY DOOR.
//
// The belt of such a conversation holds no shell and no file tool, but a belt
// is one door of many. A person's `/task`, a task with an effort, on a paired
// computer or over a workspace set, a program, a planner run, a saved harness,
// a run carried on, done again or brought back here, a waiting task started, a
// command run again: each used to start a worker built fresh in internal/run,
// with a shell and the file tools in a copy of a folder here, under either
// mark. These tests hold every one of those doors shut by name, under both
// marks, and the run road's own body behind them (tools_off_computer.go).

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/plandb"
	"github.com/Agent-Field/codeaf/internal/subharness"
)

// offComputerMarks is each mark that keeps a conversation off this computer.
var offComputerMarks = map[string]func(*Config){
	"app tools only": func(config *Config) { config.AppToolsOnly = true },
	"off computer":   func(config *Config) { config.OffComputer = true },
}

// keptOffWorkAgent is a conversation that, unmarked, would start a real run
// on the bash belt here: a repository, a place, and an engine double that
// records whether it was ever started.
func keptOffWorkAgent(t *testing.T, mark func(*Config)) (*Agent, *beltRunDouble, *int32) {
	t.Helper()
	t.Setenv("CODEAF_TASK_BELT", "bash")
	double := newBeltRunDouble("done")
	// A run that did start must not hang the test's cleanup.
	double.honoursStop = true
	registerBeltRunEngine(t, double)
	dir := t.TempDir()
	var harnessRan int32
	agent, _ := newTestAgent(t, beltRunCompleter{text: "done"}, func(config *Config) {
		config.Workspace = newTestRepo(t)
		config.Place = Place{Dir: dir}
		config.SessionFile = filepath.Join(dir, placeTranscript)
		config.AskConsent = false
		config.Harnesses = []subharness.Entry{researchEntry}
		config.RunHarness = func(context.Context, string, string, string, func(subharness.Trail)) (string, subharness.Usage, error) {
			atomic.AddInt32(&harnessRan, 1)
			return "the report", subharness.Usage{}, nil
		}
		mark(config)
	})
	return agent, double, &harnessRan
}

func TestAConversationKeptOffThisComputerStartsNoWorkByAnyDoor(t *testing.T) {
	ctx := context.Background()
	doors := []struct {
		name string
		open func(a *Agent) error
	}{
		{"task", func(a *Agent) error { _, _, _, err := a.StartTask(ctx, "fix the nil map crash", false); return err }},
		{"task with an effort", func(a *Agent) error {
			_, _, _, err := a.StartTaskEffort(ctx, "fix the nil map crash", false, "best")
			return err
		}},
		{"task on a paired computer", func(a *Agent) error {
			_, _, _, err := a.StartTaskOn(ctx, "fix the nil map crash", false, "studio")
			return err
		}},
		{"task over a workspace set", func(a *Agent) error {
			_, _, _, err := a.StartTaskInWorkspaceSet(ctx, "fix the nil map crash", WorkspaceSetRequest{Primary: "app"})
			return err
		}},
		{"program", func(a *Agent) error {
			_, _, _, err := a.StartDelegate(ctx, "claude", "fix the nil map crash")
			return err
		}},
		{"planner run", func(a *Agent) error { _, err := a.RunOrchestrate(ctx, "audit the repository", "", 0); return err }},
		{"sub-harness", func(a *Agent) error { _, _, err := a.SubharnessRun(ctx, "research", nil); return err }},
		{"saved harness", func(a *Agent) error {
			_, err := a.RunHarnessRequestWithClientID(ctx, "research", harnessTurn, "", "client-1")
			return err
		}},
		{"run brought here", func(a *Agent) error { _, err := a.RunTaskHere(ctx, 1); return err }},
		{"run carried on", func(a *Agent) error { _, err := a.ContinueRun(ctx, 1); return err }},
		{"task carried on", func(a *Agent) error { return a.ContinueTask(1, "carry on") }},
		{"task done again", func(a *Agent) error { return a.RetryTask(1) }},
		{"task done again stronger", func(a *Agent) error { _, _, err := a.RedoStronger(ctx, 1); return err }},
		{"waiting task started", func(a *Agent) error { return a.RetryParkedTask(1) }},
		{"task run again with new models", func(a *Agent) error {
			_, err := a.TaskRoutingAct(ctx, "1", TaskRoutingAction{Kind: TaskRoutingSame, Rerun: true})
			return err
		}},
		{"task retried with new models", func(a *Agent) error {
			_, err := a.TaskRoutingAct(ctx, "1", TaskRoutingAction{Kind: TaskRoutingRetry})
			return err
		}},
		{"part retried", func(a *Agent) error {
			_, err := a.TaskRoutingAct(ctx, "1", TaskRoutingAction{PartRetry: &TaskPartRetry{}})
			return err
		}},
		{"held plan task released", func(a *Agent) error { return a.PlanResume("1") }},
		{"proposal started from the app", func(a *Agent) error { return a.AppTaskAction(AppTaskIntent{ID: "1", Action: "start"}) }},
		{"task retried from the app", func(a *Agent) error { return a.AppTaskAction(AppTaskIntent{ID: "1", Action: "retry"}) }},
		{"task carried on from the app", func(a *Agent) error {
			return a.AppTaskAction(AppTaskIntent{ID: "1", Action: "continue"})
		}},
		{"task resumed from the app", func(a *Agent) error { return a.AppTaskAction(AppTaskIntent{ID: "1", Action: "resume"}) }},
		{"your call answered not right", func(a *Agent) error {
			return a.AppTaskAction(AppTaskIntent{ID: "1", Action: "decide", Verb: "not_right", Text: "again"})
		}},
		{"quick task promoted", func(a *Agent) error {
			_, _, err := a.AppQuickTaskAction(AppTaskIntent{ID: "1", Action: "promote"})
			return err
		}},
		{"run road body", func(a *Agent) error {
			_, _, err := a.startOrJoinTaskRunVia(ctx, 7, "Fix the crash", "fix the nil map crash", nil, taskStand{}, "", nil)
			return err
		}},
	}
	for markName, mark := range offComputerMarks {
		for _, door := range doors {
			t.Run(markName+"/"+door.name, func(t *testing.T) {
				agent, double, harnessRan := keptOffWorkAgent(t, mark)
				err := door.open(agent)
				if !errors.Is(err, ErrOffComputerWork) {
					t.Fatalf("the %s door answered %v, want it refused as kept off this computer", door.name, err)
				}
				if double.didRun() || atomic.LoadInt32(harnessRan) != 0 {
					t.Fatalf("the %s door started work here (run %v, harness %d)", door.name, double.didRun(), atomic.LoadInt32(harnessRan))
				}
				agent.beltMu.Lock()
				run := agent.beltRun
				agent.beltMu.Unlock()
				if run != nil {
					t.Fatalf("the %s door left a run %d behind", door.name, run.row)
				}
				if g := agent.graph(); g != nil {
					g.mu.Lock()
					nodes := len(g.nodes)
					g.mu.Unlock()
					if nodes != 0 {
						t.Fatalf("the %s door admitted %d tasks", door.name, nodes)
					}
				}
			})
		}
	}
}

// THE WORDS ARE PLAIN AND SAY WHAT TO DO: no internal name, and the road that
// is open.
func TestTheOffComputerWorkRefusalSaysWhatToDo(t *testing.T) {
	words := ErrOffComputerWork.Error()
	for _, internal := range []string{"belt", "AppToolsOnly", "OffComputer", "session", "bash"} {
		if strings.Contains(words, internal) {
			t.Errorf("the refusal names %q: %q", internal, words)
		}
	}
	if !strings.Contains(words, "start the work as a task in the project that holds its files") {
		t.Errorf("the refusal does not say what the person can do: %q", words)
	}
}

// A COMMAND IS NOT RUN AGAIN HERE EITHER, and its facts say so in a word every
// surface already reads.
func TestAConversationKeptOffThisComputerRunsNoCommandAgain(t *testing.T) {
	for markName, mark := range offComputerMarks {
		t.Run(markName, func(t *testing.T) {
			dir := t.TempDir()
			agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
				c.Place = Place{Dir: dir}
				c.SessionFile = Place{Dir: dir}.Transcript()
				mark(c)
			})
			started := time.UnixMilli(1_700_000_000_000)
			agent.keepProcessNotice(JobNotice{ID: 970, Kind: JobKindCommand, Command: "printf again", State: JobDone,
				Started: started, Ended: started.Add(time.Second), Dir: agent.config.Workspace})
			facts, err := agent.ProcessActions(context.Background(), 970, started.UnixMilli())
			if err != nil {
				t.Fatal(err)
			}
			if facts.Rerun.Available || facts.Rerun.Reason != ProcessActionUnsupported {
				t.Fatalf("the command's rerun facts = %+v, want it shown unavailable", facts.Rerun)
			}
			_, err = agent.RerunProcessAt(context.Background(), 970, started.UnixMilli())
			var refused *ProcessActionRefused
			if !errors.Is(err, ErrOffComputerWork) || !errors.As(err, &refused) || refused.Reason != ProcessActionUnsupported {
				t.Fatalf("the command was run again, or refused in words a surface cannot place: %v", err)
			}
			if got := len(agent.jobs.all()); got != 0 {
				t.Fatalf("%d commands were started here", got)
			}
		})
	}
}

// NO SAVED HARNESS IS OFFERED OR RUN: its registry and runner are gone from the
// conversation, a turn whose words match a harness's cues raises no card, and
// the turn is answered by the conversation's own model.
func TestAConversationKeptOffThisComputerIsOfferedNoHarness(t *testing.T) {
	for markName, mark := range offComputerMarks {
		t.Run(markName, func(t *testing.T) {
			var ran int32
			completer := &scriptedCompleter{steps: []step{finalText("here is what I know")}}
			agent, _ := newTestAgent(t, completer, func(config *Config) {
				config.AskConsent = true
				config.Harnesses = []subharness.Entry{researchEntry}
				config.TaskModels = func() []string { return testModels }
				config.RunHarness = func(context.Context, string, string, string, func(subharness.Trail)) (string, subharness.Usage, error) {
					atomic.AddInt32(&ran, 1)
					return "the report", subharness.Usage{}, nil
				}
				config.Subharnesses = registryWith(t, &fakeGeneralist{}, &fakeRunner{manifest: theProgram()})
				config.Delegates = testPrograms("senior-dev")
				mark(config)
			})
			if agent.config.RunHarness != nil || agent.config.Harnesses != nil || agent.config.Subharnesses != nil ||
				agent.config.HarnessStore != nil || agent.config.Delegates != nil {
				t.Fatal("a conversation kept off this computer kept a seam that runs work here")
			}
			events, err := agent.Submit(context.Background(), harnessTurn)
			if err != nil {
				t.Fatalf("submit: %v", err)
			}
			collected := drainAnsweringHarness(t, agent, events, true)
			if _, ok := firstOfKind(collected, EventHarnessOffer); ok {
				t.Fatalf("a harness was offered: %v", kinds(collected))
			}
			if _, ok := firstOfKind(collected, EventHarnessRun); ok || atomic.LoadInt32(&ran) != 0 {
				t.Fatalf("a harness ran: %v", kinds(collected))
			}
			if completer.requests() == 0 {
				t.Fatal("the turn was never answered by the conversation's own model")
			}
		})
	}
}

// THE LAST DOOR: a run that reaches the road every start, carry-on and
// recovery takes is settled as never started, and the engine is never called.
func TestTheRunRoadDrivesNoRunForAConversationKeptOffThisComputer(t *testing.T) {
	for markName, mark := range offComputerMarks {
		t.Run(markName, func(t *testing.T) {
			agent, _, run, dir := landingSummaryFixture(t, &scriptedCompleter{})
			mark(&agent.config)
			started := 0
			engine := countingRunEngine{started: &started}
			agent.driveBeltRun(context.Background(), engine, run, RunSpec{})
			if started != 0 {
				t.Fatalf("the engine was started %d times", started)
			}
			root := beltRunTaskAt(t, dir, planRootID)
			if root == nil || root.Status != plandb.StatusFailed || !strings.Contains(root.Error, ErrOffComputerWork.Error()) {
				t.Fatalf("the run's own task = %+v, want it failed with the refusal", root)
			}
		})
	}
}

// countingRunEngine counts the runs it was asked to start.
type countingRunEngine struct{ started *int }

func (e countingRunEngine) Start(context.Context, RunSpec) RunSummary {
	*e.started++
	return RunSummary{Outcome: beltRunOutcomeDone}
}

func (countingRunEngine) Land(context.Context, *plandb.Store, string, string, string) (RunLanding, error) {
	return RunLanding{}, nil
}

// A RUN LEFT WAITING IS NOT PICKED UP: a conversation marked after it started a
// run opens with that run left interrupted, and no worker starts here.
func TestAConversationKeptOffThisComputerRecoversNoRun(t *testing.T) {
	littleMemoryHost(t)
	t.Setenv("CODEAF_TASK_BELT", "bash")
	engine := newBeltRunDouble("done")
	registerBeltRunEngine(t, engine)
	place, repo, profile := t.TempDir(), newTestRepo(t), t.TempDir()
	open := func(mark func(*Config)) *Agent {
		a, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
			c.Workspace, c.Place, c.SessionFile = repo, Place{Dir: place}, filepath.Join(place, placeTranscript)
			c.ProfileDir = profile
			// The machine is always busy, so the run waits for admission and is
			// still waiting when the app quits.
			c.AskConsent, c.TaskMaxLoad, c.TaskMinFreeMB = false, 0, 1<<40
			if mark != nil {
				mark(c)
			}
		})
		return a
	}
	first := open(nil)
	if _, _, _, err := first.StartTask(context.Background(), "the held brief", false); err != nil {
		t.Fatal(err)
	}
	first.beltMu.Lock()
	old := first.beltRun
	first.beltMu.Unlock()
	if old == nil {
		t.Fatal("the unmarked conversation started no run to recover")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-old.over:
	case <-time.After(5 * time.Second):
		t.Fatal("the first conversation's run never left")
	}
	second := open(offComputerMarks["off computer"])
	second.recoverBeltRun()
	second.beltMu.Lock()
	resumed := second.beltRun
	second.beltMu.Unlock()
	if resumed != nil || engine.didRun() {
		t.Fatalf("the marked conversation picked the run up (run %v, engine ran %v)", resumed != nil, engine.didRun())
	}
}
