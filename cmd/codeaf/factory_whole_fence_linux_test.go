package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/factory"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/remote"
)

// A FACTORY STEP RUNS ONLY UNDER ITS WHOLE FENCE (live round 9): a Linux
// computer without user namespaces can apply Landlock alone, which cannot keep
// a command from a container service that could reach the factory's own
// records. The step is refused when it is opened, with the reason, before the
// model is asked anything or any command runs; it never runs under the weaker
// fence.
func TestAFactoryStepRefusesWhereOnlyPartOfTheFenceApplies(t *testing.T) {
	t.Cleanup(executor.UseNamespaceProbeInTests(func() bool { return false }))
	root := resolvedTempDir(t)
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv(home.EnvVar, filepath.Join(root, "state"))
	t.Setenv(config.ProfileDirEnv, "")
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv(factoryPostureEnv, "")
	workspace := filepath.Join(root, "work")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	model := newScriptedStageModel(t, stageCall{"stage_result", stageModelReport})
	t.Setenv("CODEAF_BASE_URL", model.server.URL)
	t.Chdir(workspace)
	freshEngineProcess(t)

	proc, err := openEngineProcess()
	if err != nil {
		t.Fatal(err)
	}
	launch, err := openV3Launch(proc, engineLaunchOptions(remote.Hello{Version: remote.Version, Workspace: workspace}, workspace, ""))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(root, "factory"))
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.Add(context.Background(), factory.Item{
		Title: "write the notes", Repo: "work", Tier: factory.TierOwner,
		Stages: []factory.Stage{{Name: "write", Kind: factory.StageChat, Ask: "write the notes", Until: "done", On: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(id, func(it *factory.Item) error { it.Stream = &factory.Stream{}; return nil }); err != nil {
		t.Fatal(err)
	}
	it, _ := st.Get(id)

	maker := factoryStageMaker(st, workspace, "", launch.Config).(stageMaker)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	chat, err := maker.Open(ctx, factoryrun.ConversationSpec{Item: it, Name: "write", Brief: "write the notes", Dir: workspace, Stage: &repairReportDoor{}})
	if err == nil {
		if chat != nil {
			chat.Close()
		}
		t.Fatal("a factory step was opened on a computer that can apply only part of its fence")
	}
	if !errors.Is(err, executor.ErrFenceRequired) {
		t.Fatalf("the refusal = %v, want the fence's stated reason", err)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.briefs) != 0 {
		t.Fatalf("the model was asked %d time(s) before the refusal", len(model.briefs))
	}
}
