package session

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/googleroute"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/store"
)

const (
	googleTestLocal = "local/model"
	googleTestOther = "deepseek/model"
)

func googleTestSources(unsafeAddress string) modelsource.Set {
	return modelsource.NewSet(
		modelsource.Connected{Source: modelsource.Source{ID: "custom-local", Written: "local", KeyOptional: true}, Address: "http://localhost:11434/v1"},
		modelsource.Connected{Source: modelsource.Source{ID: "deepseek", Written: "deepseek"}, Address: unsafeAddress, Key: "test-key"},
	)
}

// C2 and C6: The armed definitions follow the actual route, without changing the Slack definitions.
func TestGoogleToolDefinitionsFollowModelSwitch(t *testing.T) {
	recorder := &blockRecorder{steps: []step{
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("first"), nil },
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("second"), nil },
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("third"), nil },
	}}
	agent, _ := newTestAgent(t, recorder, func(c *Config) {
		c.Model = googleTestLocal
		c.Sources = googleTestSources("https://api.example.com/v1")
		c.connectHub = &fakeHub{connected: true}
	})
	for _, status := range []connectStatus{googleStatus(), slackStatus()} {
		if _, err := agent.armFamily(agent.familyTools(status)); err != nil {
			t.Fatal(err)
		}
	}
	for index, model := range []string{googleTestLocal, googleTestOther, googleTestLocal} {
		agent.SetModel(model)
		if ev, failed := firstOfKind(collect(t, mustSubmit(t, agent, "hello")), EventError); failed {
			t.Fatalf("untainted turn on %s failed: %v", model, ev.Err)
		}
		definitions := recorder.blockAt(t, index)
		for name := range googleFamily {
			if _, present := definitions[name]; present != (model == googleTestLocal) {
				t.Errorf("%s present on %s = %v", name, model, present)
			}
		}
		for _, tool := range agent.familyTools(slackStatus()) {
			if _, present := definitions[tool.Name]; !present {
				t.Errorf("%s missing on %s", tool.Name, model)
			}
		}
	}
}

// C2: Discovering, arming, and calling Google directly all give the same refusal.
func TestUnsafeRouteRefusesGoogleAtTheToolGate(t *testing.T) {
	hub := &fakeHub{connected: true, transport: &stubTransport{answer: `{"messages":[]}`}}
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
		c.Model = googleTestOther
		c.Sources = googleTestSources("https://api.example.com/v1")
		c.connectHub = hub
	})
	const refusal = "Gmail and Calendar only work with OpenRouter or a model on your own computer, so your Google data never reaches a provider that may train on it. Switch models to use them."
	if text, failed, err := agent.useService(t.Context(), "google", ""); text != refusal || !failed || err != nil || agent.hasTool("gmail_search") {
		t.Fatalf("use_service = %q, %v, %v", text, failed, err)
	}
	if text, failed, err := agent.servicesTool().Execute(t.Context(), []byte(`{"filter":"google"}`)); text != refusal || failed || err != nil {
		t.Fatalf("services = %q, %v, %v", text, failed, err)
	}
	for name := range googleFamily {
		var call ai.ToolCall
		call.Function.Name, call.Function.Arguments = name, "{}"
		if result := agent.executeTool(t.Context(), agent.newEpisode(), nil, call, "{}"); result.text != refusal || !result.isError {
			t.Errorf("unarmed %s = %+v", name, result)
		}
		if result, allowed := agent.approve(t.Context(), nil, call); allowed || result.text != refusal {
			t.Errorf("approval gate for %s = %+v, allowed %v", name, result, allowed)
		}
	}
	if n := hub.transport.calls(); n != 0 {
		t.Fatalf("refused tools made %d Google requests", n)
	}
}

// C3: The first successful Google result marks the journal, and both the marker and the result can restore it.
func TestGoogleDataJournalSurvivesCopiesAndResume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.jsonl")
	completer := &scriptedCompleter{}
	agent, _ := newTestAgent(t, completer, func(c *Config) { c.SessionFile = path })
	appendResult := func(id, text string, outcome toolResult) {
		call := ai.ToolCall{ID: id}
		call.Function.Name = "gmail_read"
		agent.record(ai.Message{Role: "assistant", ToolCalls: []ai.ToolCall{call}})
		result := textMessage("tool", text)
		result.ToolCallID = id
		agent.recordToolResult(call.Function.Name, result, outcome)
	}
	appendResult("refused", googleroute.ToolRefusal, toolResult{isError: true, harness: true})
	appendResult("failed", "mail service unavailable", toolResult{isError: true, invoked: true})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if agent.hasGoogleData() || ReadTranscriptBytes(before).GoogleData {
		t.Fatal("refusals and errors tainted the journal prefix")
	}
	appendResult("read", "A mail message", toolResult{invoked: true})
	appendResult("more", "Another mail message", toolResult{invoked: true})
	full, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(t.TempDir(), "copy.jsonl")
	if err := os.WriteFile(copyPath, full, 0o600); err != nil {
		t.Fatal(err)
	}
	var markerCount int
	var noMarker []byte
	for _, line := range bytes.SplitAfter(full, []byte("\n")) {
		if bytes.Contains(line, []byte(`"type":"google_data"`)) {
			markerCount++
		} else {
			noMarker = append(noMarker, line...)
		}
	}
	if markerCount != 1 || !agent.hasGoogleData() || !ReadTranscriptBytes(noMarker).GoogleData || !ReadTranscript(copyPath).GoogleData {
		t.Fatalf("Google mark did not survive replay (marker count %d)", markerCount)
	}
	resumed, _ := newTestAgent(t, completer, func(c *Config) { c.SessionFile = copyPath })
	if !resumed.hasGoogleData() {
		t.Fatal("resumed copy lost its Google mark")
	}
}

// C3 and C6: A chat on the direct route can send before it holds Google data. Afterwards both request roads refuse before transport.
func TestGoogleDataStopsAnUnsafeModelBeforeTransport(t *testing.T) {
	server := newClientDoorServer(t, "done")
	agent, err := newTestProviderAgent(t, Config{
		Workspace: t.TempDir(), Model: googleTestOther, Sources: googleTestSources(server.URL), DeterministicNames: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	messages := []ai.Message{textMessage("user", "hello")}
	ctx := provider.WithoutStream(t.Context())
	if _, _, err := agent.completeWithNamedModel(ctx, purposeTurn, messages, googleTestOther); err != nil {
		t.Fatal(err)
	}
	doc, err := newDocClient(agent.config)
	if err != nil {
		t.Fatal(err)
	}
	before := len(server.allRequests())
	if before == 0 {
		t.Fatal("untainted chat did not reach the direct route")
	}
	agent.mu.Lock()
	agent.markGoogleDataLocked()
	agent.mu.Unlock()
	const refusal = "This chat contains Gmail or Calendar content, so it can only continue with OpenRouter or a local model."
	if _, _, err := agent.completeWithNamedModel(ctx, purposeTurn, messages, googleTestOther); !isGoogleRouteRefusal(err) || err.Error() != refusal {
		t.Fatalf("session door returned %v", err)
	}
	if _, err := doc.ParseDocument(ctx, provider.DocumentRequest{Filename: "note.txt", MediaType: "text/plain", Data: []byte("note"), Engine: provider.DocumentParseNative}); !isGoogleRouteRefusal(err) {
		t.Fatalf("document adapter returned %v", err)
	}
	event, failed := firstOfKind(collect(t, mustSubmit(t, agent, "continue")), EventError)
	if !failed || event.Err == nil || event.Err.Error() != refusal {
		t.Fatalf("person saw %+v instead of the route refusal", event)
	}
	if got := len(server.allRequests()); got != before {
		t.Fatalf("unsafe route received %d additional requests", got-before)
	}
}

// C3: Children start with their parent's restriction, and handed-back Google results restrict the parent.
func TestGoogleDataFollowsChildConversationResults(t *testing.T) {
	parent, _ := newTestAgent(t, &scriptedCompleter{}, nil)
	cfg := parent.config
	cfg.Model = "test/child"
	child, err := parent.newChildAgent(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Close() })
	child.mu.Lock()
	child.markGoogleDataLocked()
	child.mu.Unlock()
	if parent.hasGoogleData() {
		t.Fatal("the child's flag changed the parent before it received any result")
	}
	parent.inheritGoogleData(child)
	sibling, err := parent.newChildAgent(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sibling.Close() })
	if !parent.hasGoogleData() || !sibling.hasGoogleData() {
		t.Fatal("the restriction was lost on transfer")
	}
}

// C4: A tainted exchange skips an unsafe title and an unsafe memory reflex. A summary can still use the chat's safe model.
func TestGoogleDataGatesBackgroundReaders(t *testing.T) {
	var sent []string
	reply := &replyCompleter{answer: func(_ context.Context, _ []ai.Message, request ai.Request) (*ai.Response, error) {
		sent = append(sent, request.Model)
		return textResponse("The person asked what was in their inbox, and the assistant read the newest messages and flagged the three that need an answer today."), nil
	}}
	agent, _ := newTestAgent(t, reply, func(c *Config) {
		c.Model, c.OneModel = googleTestOther, true
		c.Sources = googleTestSources("https://api.example.com/v1")
	})
	agent.mu.Lock()
	agent.markGoogleDataLocked()
	agent.mu.Unlock()
	agent.noticeTurn("remember my inbox", "my mail", true, nil, store.MemoryContext{}, true)
	if title, again := agent.askForName(t.Context(), "read my mail", "my mail", googleTestOther); title.full != "" || again {
		t.Fatalf("unsafe title was not skipped: %+v, retry %v", title, again)
	}
	if len(sent) != 0 {
		t.Fatalf("unsafe background requests: %v", sent)
	}
	agent.SetModel(googleTestLocal)
	plan := summaryPlan{model: googleTestOther, window: 4096, ceiling: 256, answer: 128}
	if _, answered, err := agent.askForSummary(t.Context(), plan, "", strings.Repeat("User: earlier detail.\n", 100)); err != nil || answered != googleTestLocal {
		t.Fatalf("summary answered on %q: %v", answered, err)
	}
	if len(sent) != 1 {
		t.Fatalf("summary sent %v, want one request", sent)
	}
}

// C4: Even on a safe route, the state card may update while the shared memory noticer stays off.
func TestGoogleDataAllowsOnlyConversationLocalState(t *testing.T) {
	brain, err := store.Open(filepath.Join(t.TempDir(), "brain.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = brain.Close() })
	reply := &replyCompleter{answer: func(_ context.Context, messages []ai.Message, _ ai.Request) (*ai.Response, error) {
		if len(messages) == 0 || strings.Contains(messageContentText(messages[0]), "worth remembering") {
			t.Error("the restricted exchange reached the shared memory prompt")
		}
		return textResponse(`{"state":{"goal":"organize the inbox"},"keep":"private inbox content","scope":"user","durability":"durable_fact"}`), nil
	}}
	profile := t.TempDir()
	agent, _ := newTestAgent(t, reply, func(c *Config) {
		c.Model, c.OneModel, c.Memory, c.ProfileDir = googleTestLocal, true, brain, profile
		c.Sources = googleTestSources("https://api.example.com/v1")
	})
	agent.mu.Lock()
	agent.markGoogleDataLocked()
	agent.mu.Unlock()
	agent.noticeTurn("organize my mail", "I sorted the inbox", true, nil, store.MemoryContext{}, true)
	if reply.calls.Load() != 1 || !strings.Contains(agent.stateCardText(), "organize the inbox") {
		t.Fatalf("the safe state card did not update: calls %d, state %q", reply.calls.Load(), agent.stateCardText())
	}
	lines, err := agent.Memories("")
	if err != nil || len(lines) != 0 {
		t.Fatalf("the restricted exchange wrote shared memories: %+v, %v", lines, err)
	}
}
