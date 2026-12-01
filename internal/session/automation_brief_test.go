package session

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/automation"
)

func TestRatifiedMorningBriefCompletesWithAskAndNoTools(t *testing.T) {
	for _, status := range []automation.Status{automation.StatusActive, automation.StatusPaused, automation.StatusFinished} {
		t.Run(string(status), func(t *testing.T) { checkRatifiedMorningBrief(t, status) })
	}
}

func checkRatifiedMorningBrief(t *testing.T, status automation.Status) {
	store := automationStoreFor(t)
	item, err := store.Create(automation.Automation{
		Title: "Morning brief", Workspace: t.TempDir(), Workstream: "the-project", CreatedBy: automation.PersonCreator(), AnswersIn: automation.ScopeNotHere,
		Status: automation.StatusProposed, Schedule: automation.Schedule{Every: "1d"},
		Action: automation.Action{Do: automation.MorningBriefStarter},
	})
	if err != nil {
		t.Fatal(err)
	}
	item, err = store.Ratify(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	item.Action = automation.Action{Do: "Summarize the recorded work."}
	item, err = store.Update(item)
	if err != nil {
		t.Fatal(err)
	}
	if item.Action.MorningBriefProject != "the-project" {
		t.Fatal("editing the action removed the ratified project binding")
	}
	item.Status = status
	runner := NewAutomationRunner(func(workspace string) (Config, error) {
		return Config{Workspace: workspace, Model: "test/model", System: "SYSTEM", ApprovalPosture: "ask"}, nil
	}, store.Root()).(*automationRunner)
	t.Setenv("CODEAF_HOME", t.TempDir())
	seedMorningBriefTask(t, "the-project", "0123456789abcdef", "cobalt release complete")
	seedMorningBriefTask(t, "another-project", "1123456789abcdef", "outside scope secret")
	var tools []string
	runner.child = func(cfg Config) (*Agent, error) {
		agent, err := newAgent(cfg, &scriptedCompleter{steps: []step{func(ctx context.Context, messages []ai.Message) (*ai.Response, error) {
			prompt := fmt.Sprint(messages)
			if !strings.Contains(prompt, "cobalt release complete") || strings.Contains(prompt, "outside scope secret") {
				return nil, fmt.Errorf("brief did not contain exactly the scoped project fixture")
			}
			return finalText("The cobalt release is complete.")(ctx, messages)
		}}})
		if err == nil {
			tools = automationBelt(agent)
		}
		return agent, err
	}
	result, err := runner.Work(t.Context(), item, automation.Run{ID: 1, AutomationID: item.ID}, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != automation.OutcomeDone || !strings.Contains(result.Detail, "cobalt release is complete") || len(tools) != 0 {
		t.Fatalf("read-only brief did not finish with an empty tool belt: result=%+v tools=%v", result, tools)
	}
}

func seedMorningBriefTask(t *testing.T, project, id, title string) {
	t.Helper()
	place := Place{Dir: filepath.Join(PlacesRoot(), "-fixture", id), Workspace: t.TempDir()}
	if err := SaveMeta(place.Dir, Meta{ID: id, Workspace: place.Workspace, Workstream: project}); err != nil {
		t.Fatal(err)
	}
	writeCheckpoint(t, place.Tasks(), taskDocument{Type: taskDocumentType, Version: taskFileVersion, Seq: 1,
		Nodes: []taskRecord{{ID: 1, Title: title, State: TaskDone, Brief: "fixture", Acceptance: "fixture"}}})
}
