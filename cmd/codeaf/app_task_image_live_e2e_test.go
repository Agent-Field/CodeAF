//go:build e2e

package main

import (
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestLiveBashTaskPublishesItsOwnJPEG(t *testing.T) {
	cli := os.Getenv("CODEAF_LIVE_TASK_IMAGE_CLI")
	if cli == "" {
		t.Skip("set CODEAF_LIVE_TASK_IMAGE_CLI to a built codeaf binary")
	}
	if liveFactoryKey == "" {
		t.Fatal("no OpenRouter credential configured")
	}
	_, workspace := wakeEnvironment(t, resolvedTempDir(t))
	session.SetRunningCLI(cli)
	t.Cleanup(func() { session.SetRunningCLI("") })
	t.Setenv("CODEAF_TASK_BELT", "on")
	t.Setenv(config.ProfileDirEnv, v3Profile(t, map[string]any{
		config.KeyTaskModelsMode: "one", config.KeyTaskModelsOne: liveFactoryModel,
		"models.tiers.low": liveFactoryModel, "models.tiers.high": liveFactoryModel,
		"models.tiers.reflex": liveFactoryModel, "models.tiers.mastermind": liveFactoryModel,
		"models.tiers.worker": liveFactoryModel, "task.model": liveFactoryModel, "models.fallbacks": "",
	}))
	t.Setenv("OPENROUTER_API_KEY", liveFactoryKey)
	upstream := newLiveRecorder(t, config.DefaultBaseURL)
	t.Setenv("CODEAF_BASE_URL", upstream.server.URL)

	input, err := os.Create(filepath.Join(workspace, "input.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(input, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	if err := input.Close(); err != nil {
		t.Fatal(err)
	}

	b, _, rec := newScopeWire(t)
	agent, err := mustCreate(t, b, appwire.CreateAsk{Workspace: workspace, Model: liveFactoryModel})
	if err != nil {
		t.Fatal(err)
	}
	started, err := b.SessionAct(appwire.ActionAsk{
		Action: appwire.ActionTaskStart, Agent: agent.ID, ClientID: "live-task-jpeg",
		Task: &appwire.TaskStartInput{Solo: true, Brief: "Copy input.jpg to output.jpg with bash. Then use share_deliverable to publish output.jpg with operation_id live-jpeg-share. Do not use any image generation. After a successful share, finish the task with plandb done."},
	})
	if err != nil || started.Task == nil {
		t.Fatalf("start task: %+v, %v", started, err)
	}
	at := rec.waitFor(t, 3*time.Minute, func(name string, data any) bool {
		change, ok := data.(appwire.TaskChanged)
		return name == appwire.EventTaskChanged && ok && change.Task.ID == started.Task.ID &&
			(change.Task.State == appwire.TaskDone || change.Task.State == appwire.TaskFailed)
	})
	rec.mu.Lock()
	state := rec.data[at].(appwire.TaskChanged).Task.State
	rec.mu.Unlock()
	media, err := b.ListMedia(agent.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range media.Sources {
		if filepath.Base(row.Path) == "output.jpg" && row.TaskID == started.Task.ID && row.StepID != "" &&
			row.StepOrdinal > 0 && row.StepCount >= row.StepOrdinal && row.MIME == "image/jpeg" {
			upstream.mu.Lock()
			defer upstream.mu.Unlock()
			if len(upstream.requests) != 1 || upstream.requests[liveFactoryModel] == 0 {
				t.Fatalf("unexpected model requests: %v", upstream.requests)
			}
			t.Logf("task=%s step=%s ordinal=%d count=%d state=%s model=%s", row.TaskID, row.StepID, row.StepOrdinal, row.StepCount, state, liveFactoryModel)
			return
		}
	}
	t.Fatalf("task %s (%s) did not publish an attributed JPEG: %+v", started.Task.ID, state, media.Sources)
}
