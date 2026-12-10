package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestDoWorkerLooksWithItsConnectedImageModel(t *testing.T) {
	beltRunEnv(t)
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ZHIPU_API_KEY", "")
	t.Setenv("CODEAF_PLANDB_BIN", beltPlandbDoor(t))
	profile := config.ProfileDir()
	const model = "z-ai/glm-5.4"
	if err := config.WriteSources(profile, []config.PersistedSource{{ID: "z-ai", Written: "z-ai", Key: "fixture-key", Door: "coding-plan"}}); err != nil {
		t.Fatal(err)
	}
	settings, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	service, bare := settings.Sources.For(model)
	if service.Source.ID != "z-ai" || bare != "glm-5.4" {
		t.Fatalf("fixture model resolves to %s/%s", service.Source.ID, bare)
	}
	if err := catalog.Remember(config.CatalogOptionsFor(service, profile), []catalog.Model{{
		ID: bare, InputModalities: []string{"text", "image"}, OutputModalities: []string{"text"},
	}}); err != nil {
		t.Fatal(err)
	}
	oldCatalog := sharedCatalog
	sharedCatalog = func(config.Config, ...*poolErrands) *catalog.Catalog { return &catalog.Catalog{} }
	t.Cleanup(func() { sharedCatalog = oldCatalog })
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "shot.png"), []byte("fixture image"), 0o600); err != nil {
		t.Fatal(err)
	}
	seat := &doVisionSeat{}
	var stderr strings.Builder
	result, err := runErrand(doRequest{
		task: "look at shot.png", workspace: workspace, timeout: 30 * time.Second, slots: bound(1),
		stdout: io.Discard, stderr: &stderr, yesSpend: true,
		newBeltCompleter: func(string) session.Completer { return seat },
	}, config.Seats{
		Work: config.Seat{Model: model}, Plan: config.Seat{Model: model}, Check: config.Seat{Model: model},
	})
	if err != nil || !seat.sawResult {
		t.Fatalf("run stop = %v, saw image result = %v, err = %v\n%s\n%+v", result.resolvedStop(), seat.sawResult, err, &stderr, result)
	}
}

type doVisionSeat struct {
	asked     bool
	sawResult bool
}

func (s *doVisionSeat) CompleteWithMessages(_ context.Context, messages []ai.Message, opts ...ai.Option) (*ai.Response, error) {
	var request ai.Request
	for _, opt := range opts {
		if err := opt(&request); err != nil {
			return nil, err
		}
	}
	if len(messages) == 1 && slices.ContainsFunc(messages[0].Content, func(part ai.ContentPart) bool { return part.Type == "image_url" }) {
		if request.Model != "glm-5.4" {
			return nil, fmt.Errorf("image call used wire model %q, want glm-5.4", request.Model)
		}
		return beltTextReply("fixture image text"), nil
	}
	if !s.asked {
		if !slices.ContainsFunc(request.Tools, func(tool ai.ToolDefinition) bool { return tool.Function.Name == "view_image" }) {
			return nil, fmt.Errorf("view_image is missing from the worker's belt")
		}
		s.asked = true
		response := beltToolReply("true")
		response.Choices[0].Message.ToolCalls[0].Function = ai.ToolCallFunction{Name: "view_image", Arguments: `{"path":"shot.png"}`}
		return response, nil
	}
	for _, message := range messages {
		if message.Role == "tool" && slices.ContainsFunc(message.Content, func(part ai.ContentPart) bool {
			return strings.Contains(part.Text, "seen by z-ai/glm-5.4: fixture image text")
		}) {
			s.sawResult = true
		}
	}
	return nil, fmt.Errorf("fixture stops after the image tool returns")
}
