package session

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/crewroute"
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
	const refusal = "Gmail and Calendar only work with Claude, GPT or Gemini models through OpenRouter, or a model on your own computer, so your Google data never reaches a provider that may train on it. Switch models to use them."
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
	const refusal = "This chat contains Gmail or Calendar content, so it can only continue with a Claude, GPT or Gemini model through OpenRouter, or a model on your own computer."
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

type fakeRouterTransport func(*http.Request) (*http.Response, error)

func (f fakeRouterTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeOpenRouterHTTP(t *testing.T, respond func(body map[string]json.RawMessage) (int, string)) (*http.Client, func() [][]byte) {
	t.Helper()
	var mu sync.Mutex
	var bodies [][]byte
	client := &http.Client{Transport: fakeRouterTransport(func(r *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		bodies = append(bodies, raw)
		mu.Unlock()
		var decoded map[string]json.RawMessage
		_ = json.Unmarshal(raw, &decoded)
		status, payload := http.StatusOK, `{"model":"anthropic/claude-sonnet-5.5","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`
		if respond != nil {
			status, payload = respond(decoded)
		}
		return &http.Response{
			StatusCode: status,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(payload)),
			Request:    r,
		}, nil
	})}
	return client, func() [][]byte {
		mu.Lock()
		defer mu.Unlock()
		return append([][]byte(nil), bodies...)
	}
}

func openRouterTestSources() modelsource.Set {
	return modelsource.NewSet(modelsource.Connected{
		Source:  modelsource.DefaultSource("https://openrouter.ai/api/v1"),
		Address: "https://openrouter.ai/api/v1",
		Key:     "sk-or-test-key",
	})
}

// C1, C2, C3, C5: OpenRouter chats holding Google data allow only allowlisted
// families with provider.zdr = true and data_collection = "deny"; non-Google
// chats omit zdr; local routes accept any model and omit zdr.
func TestGoogleDataOpenRouterAllowlistAndZDR(t *testing.T) {
	httpClient, sentBodies := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
		return http.StatusOK, `{"model":` + string(body["model"]) + `,"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`
	})
	wireClient, err := provider.NewClient(provider.Config{
		SourceID:   modelsource.DefaultID,
		APIKey:     "sk-or-test-key",
		BaseURL:    "https://openrouter.ai/api/v1",
		Model:      "anthropic/claude-sonnet-5.5",
		Routing:    provider.StaticRouting(provider.RoutingSimple),
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := newTestAgentWithConfig(t, Config{
		Workspace:          t.TempDir(),
		Model:              "anthropic/claude-sonnet-5.5",
		Sources:            openRouterTestSources(),
		DeterministicNames: true,
	}, wireClient)
	if err != nil {
		t.Fatal(err)
	}

	ctx := provider.WithoutStream(t.Context())
	msgs := []ai.Message{textMessage("user", "hello")}

	// C3: No Google data -> data_collection=deny, no zdr key.
	if _, _, err := agent.completeWithNamedModel(ctx, purposeTurn, msgs, "deepseek/deepseek-v4.1-flash"); err != nil {
		t.Fatalf("untainted OpenRouter request failed: %v", err)
	}
	gotBodies := sentBodies()
	if len(gotBodies) != 1 {
		t.Fatalf("expected 1 request before Google data, got %d", len(gotBodies))
	}
	var req map[string]json.RawMessage
	if err := json.Unmarshal(gotBodies[0], &req); err != nil {
		t.Fatal(err)
	}
	var prefs map[string]json.RawMessage
	if err := json.Unmarshal(req["provider"], &prefs); err != nil {
		t.Fatalf("missing provider prefs: %s", gotBodies[0])
	}
	if string(prefs["data_collection"]) != `"deny"` {
		t.Fatalf("C3 data_collection = %s, want deny", prefs["data_collection"])
	}
	if _, hasZDR := prefs["zdr"]; hasZDR {
		t.Fatalf("C3 non-Google request unexpectedly carried zdr: %s", req["provider"])
	}

	// Mark chat as holding Google data.
	agent.mu.Lock()
	agent.markGoogleDataLocked()
	agent.mu.Unlock()
	beforeRefused := len(sentBodies())

	// C1: Disallowed OpenRouter models are refused with ChatRefusal and send nothing.
	for _, disallowed := range []string{
		"deepseek/deepseek-v4.1-flash",
		"qwen/qwen3-coder",
		"openrouter/auto",
		"openai/gpt-oss-120b",
		"google/gemma-3-27b-it",
	} {
		if _, _, err := agent.completeWithNamedModel(ctx, purposeTurn, msgs, disallowed); !isGoogleRouteRefusal(err) || err.Error() != googleroute.ChatRefusal {
			t.Errorf("C1 model %q returned %v, want ChatRefusal", disallowed, err)
		}
	}
	if got := len(sentBodies()); got != beforeRefused {
		t.Fatalf("C1 disallowed models sent %d requests to router", got-beforeRefused)
	}

	// C2: Allowed OpenRouter models succeed and carry provider.zdr == true and data_collection == "deny".
	for _, allowed := range []string{
		"anthropic/claude-sonnet-5.5",
		"openai/gpt-5.2",
		"google/gemini-3.5-flash",
	} {
		before := len(sentBodies())
		if _, _, err := agent.completeWithNamedModel(ctx, purposeTurn, msgs, allowed); err != nil {
			t.Fatalf("C2 allowed model %q failed: %v", allowed, err)
		}
		after := sentBodies()
		if len(after) != before+1 {
			t.Fatalf("C2 allowed model %q sent %d requests, want 1", allowed, len(after)-before)
		}
		var req map[string]json.RawMessage
		if err := json.Unmarshal(after[len(after)-1], &req); err != nil {
			t.Fatal(err)
		}
		var prefs map[string]json.RawMessage
		if err := json.Unmarshal(req["provider"], &prefs); err != nil {
			t.Fatalf("C2 model %q missing provider prefs: %s", allowed, after[len(after)-1])
		}
		if string(prefs["zdr"]) != "true" || string(prefs["data_collection"]) != `"deny"` {
			t.Fatalf("C2 model %q provider = %s, want zdr=true and data_collection=deny", allowed, req["provider"])
		}
	}

	// C5: Local routes (Ollama on localhost, custom source on private address) accept any model and omit zdr.
	for _, local := range []struct {
		name  string
		route modelsource.Connected
		model string
	}{
		{"ollama localhost", modelsource.Connected{Source: modelsource.Source{ID: "ollama", Written: "ollama", KeyOptional: true}, Address: "http://localhost:11434/v1"}, "ollama/deepseek-r1"},
		{"custom private", modelsource.Connected{Source: modelsource.Source{ID: "custom-local", Written: "local", KeyOptional: true}, Address: "http://10.9.2.3:8080/v1"}, "local/qwen3-coder"},
	} {
		t.Run(local.name, func(t *testing.T) {
			localHTTP, localBodies := fakeOpenRouterHTTP(t, nil)
			localClient, err := provider.NewClient(provider.Config{
				SourceID:    local.route.Source.ID,
				BaseURL:     local.route.Address,
				Direct:      true,
				KeyOptional: true,
				Model:       local.model,
				Routing:     provider.StaticRouting(provider.RoutingSimple),
				HTTPClient:  localHTTP,
			})
			if err != nil {
				t.Fatal(err)
			}
			localAgent, err := newTestAgentWithConfig(t, Config{
				Workspace:          t.TempDir(),
				Model:              local.model,
				Sources:            modelsource.NewSet(local.route),
				DeterministicNames: true,
			}, localClient)
			if err != nil {
				t.Fatal(err)
			}
			localAgent.mu.Lock()
			localAgent.markGoogleDataLocked()
			localAgent.mu.Unlock()
			if _, _, err := localAgent.completeWithNamedModel(ctx, purposeTurn, msgs, local.model); err != nil {
				t.Fatalf("C5 local route %s refused model %q: %v", local.name, local.model, err)
			}
			sent := localBodies()
			if len(sent) != 1 {
				t.Fatalf("C5 local route sent %d requests, want 1", len(sent))
			}
			if strings.Contains(string(sent[0]), `"zdr"`) {
				t.Fatalf("C5 local route %s unexpectedly sent zdr: %s", local.name, sent[0])
			}
		})
	}
}

// C4: Gmail and Calendar tools return ToolRefusal on disallowed OpenRouter
// models and stay off the belt; on an allowed OpenRouter model they run.
func TestGoogleToolsAllowlistOnOpenRouter(t *testing.T) {
	hub := &fakeHub{connected: true, transport: &stubTransport{answer: `{"messages":[]}`}}
	recorder := &blockRecorder{steps: []step{
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("disallowed"), nil },
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("allowed"), nil },
	}}
	agent, _ := newTestAgent(t, recorder, func(c *Config) {
		c.Model = "deepseek/deepseek-v4.1-flash"
		c.Sources = openRouterTestSources()
		c.connectHub = hub
	})
	if _, err := agent.armFamily(agent.familyTools(googleStatus())); err != nil {
		t.Fatal(err)
	}

	// Disallowed OpenRouter model: ToolRefusal, tool does not run, off the belt.
	var call ai.ToolCall
	call.Function.Name, call.Function.Arguments = "gmail_search", `{"query":"invoice"}`
	if res := agent.executeTool(t.Context(), agent.newEpisode(), nil, call, `{}`); res.text != googleroute.ToolRefusal || !res.isError {
		t.Fatalf("C4 disallowed gmail_search = %+v, want ToolRefusal", res)
	}
	if hub.transport.calls() != 0 {
		t.Fatalf("C4 disallowed model ran %d Google API calls", hub.transport.calls())
	}
	if ev, failed := firstOfKind(collect(t, mustSubmit(t, agent, "hello")), EventError); failed {
		t.Fatalf("untainted turn on disallowed model failed: %v", ev.Err)
	}
	for name := range googleFamily {
		if _, present := recorder.blockAt(t, 0)[name]; present {
			t.Errorf("C4 %s was left on the belt for disallowed OpenRouter model", name)
		}
	}

	// Allowed OpenRouter model: on the belt, and tool runs.
	agent.SetModel("anthropic/claude-sonnet-5.5")
	if ev, failed := firstOfKind(collect(t, mustSubmit(t, agent, "hello again")), EventError); failed {
		t.Fatalf("untainted turn on allowed model failed: %v", ev.Err)
	}
	if _, present := recorder.blockAt(t, 1)["gmail_search"]; !present {
		t.Fatal("C4 gmail_search was missing from the belt on allowed OpenRouter model")
	}
	if res := agent.executeTool(t.Context(), agent.newEpisode(), nil, call, `{}`); res.isError {
		t.Fatalf("C4 allowed gmail_search failed: %+v", res)
	}
	if hub.transport.calls() != 1 {
		t.Fatalf("C4 allowed model ran %d Google API calls, want 1", hub.transport.calls())
	}
}

// C6: Model hops in a chat holding Google data skip disallowed candidates; when
// only disallowed fallbacks remain, the turn ends with ChatRefusal and sends
// nothing to them.
func TestGoogleDataModelHopSkipsDisallowedModels(t *testing.T) {
	t.Run("skips disallowed and lands on allowed", func(t *testing.T) {
		var tried []string
		httpClient, sentBodies := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
			var m string
			_ = json.Unmarshal(body["model"], &m)
			tried = append(tried, m)
			if m == "anthropic/claude-sonnet-5.5" {
				return http.StatusNotFound, `{"error":{"message":"No endpoints found for anthropic/claude-sonnet-5.5."}}`
			}
			return http.StatusOK, `{"model":"google/gemini-3.5-flash","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"answered by gemini"}}],"usage":{"prompt_tokens":10,"completion_tokens":3}}`
		})
		wireClient, err := provider.NewClient(provider.Config{
			SourceID:   modelsource.DefaultID,
			APIKey:     "sk-or-test-key",
			BaseURL:    "https://openrouter.ai/api/v1",
			Model:      "anthropic/claude-sonnet-5.5",
			Fallbacks:  []string{"deepseek/deepseek-v4.1-flash", "google/gemini-3.5-flash"},
			Routing:    provider.StaticRouting(provider.RoutingSimple),
			HTTPClient: httpClient,
		})
		if err != nil {
			t.Fatal(err)
		}
		agent, err := newTestAgentWithConfig(t, Config{
			Workspace:          t.TempDir(),
			Model:              "anthropic/claude-sonnet-5.5",
			Sources:            openRouterTestSources(),
			DeterministicNames: true,
		}, wireClient)
		if err != nil {
			t.Fatal(err)
		}
		agent.mu.Lock()
		agent.markGoogleDataLocked()
		agent.mu.Unlock()

		events := collect(t, mustSubmit(t, agent, "summarize my mail"))
		if ev, failed := firstOfKind(events, EventError); failed {
			t.Fatalf("C6 hop failed instead of landing on Gemini: %v", ev.Err)
		}
		for _, m := range tried {
			if m == "deepseek/deepseek-v4.1-flash" {
				t.Fatalf("C6 hop sent a request to disallowed model %q (tried=%v)", m, tried)
			}
		}
		if len(tried) == 0 || tried[len(tried)-1] != "google/gemini-3.5-flash" {
			t.Fatalf("C6 tried = %v, want last model google/gemini-3.5-flash", tried)
		}
		bodies := sentBodies()
		last := bodies[len(bodies)-1]
		if !strings.Contains(string(last), `"zdr":true`) {
			t.Fatalf("C6 hopped Gemini request missing zdr:true: %s", last)
		}
	})

	t.Run("only disallowed fallbacks ends with ChatRefusal", func(t *testing.T) {
		var tried []string
		httpClient, _ := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
			var m string
			_ = json.Unmarshal(body["model"], &m)
			tried = append(tried, m)
			return http.StatusNotFound, `{"error":{"message":"No endpoints found for anthropic/claude-sonnet-5.5."}}`
		})
		wireClient, err := provider.NewClient(provider.Config{
			SourceID:   modelsource.DefaultID,
			APIKey:     "sk-or-test-key",
			BaseURL:    "https://openrouter.ai/api/v1",
			Model:      "anthropic/claude-sonnet-5.5",
			Fallbacks:  []string{"deepseek/deepseek-v4.1-flash", "qwen/qwen3-coder"},
			Routing:    provider.StaticRouting(provider.RoutingSimple),
			HTTPClient: httpClient,
		})
		if err != nil {
			t.Fatal(err)
		}
		agent, err := newTestAgentWithConfig(t, Config{
			Workspace:          t.TempDir(),
			Model:              "anthropic/claude-sonnet-5.5",
			Sources:            openRouterTestSources(),
			DeterministicNames: true,
		}, wireClient)
		if err != nil {
			t.Fatal(err)
		}
		agent.mu.Lock()
		agent.markGoogleDataLocked()
		agent.mu.Unlock()

		ev, failed := firstOfKind(collect(t, mustSubmit(t, agent, "summarize my mail")), EventError)
		if !failed || ev.Err == nil || ev.Err.Error() != googleroute.ChatRefusal {
			t.Fatalf("C6 only-disallowed fallbacks ended with %+v, want ChatRefusal", ev)
		}
		for _, m := range tried {
			if m == "deepseek/deepseek-v4.1-flash" || m == "qwen/qwen3-coder" {
				t.Fatalf("C6 sent request to disallowed fallback %q (tried=%v)", m, tried)
			}
		}
	})
}

// C7: Health substitution in a chat holding Google data never moves to a
// disallowed OpenRouter model.
func TestGoogleDataHealthSubstitutionNeverMovesToDisallowedModel(t *testing.T) {
	profile := t.TempDir()
	// Record a standing worker on a disallowed OpenRouter model, and mark the
	// allowed model as rate-limited so CrewHealthySend wants to substitute it.
	disallowed := crewroute.Pick{Seat: crewroute.Worker, Model: "deepseek/deepseek-v4.1-flash", Provider: "openrouter", Send: "deepseek/deepseek-v4.1-flash", Kind: crewroute.Metered}
	allowed := crewroute.Pick{Seat: crewroute.Worker, Model: "anthropic/claude-sonnet-5.5", Provider: "openrouter", Send: "anthropic/claude-sonnet-5.5", Kind: crewroute.Metered}
	decision := crewroute.Decision{Crew: []crewroute.Pick{disallowed}}
	config.LogCrewRoute(profile, "standing", decision, "", "", crewroute.Worker, disallowed, "", time.Time{})
	config.LogCrewRoute(profile, "failed", crewroute.Decision{Crew: []crewroute.Pick{allowed}}, "", "", crewroute.Worker, allowed, string(provider.RouteQuota), time.Now().Add(time.Hour))

	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
		c.ProfileDir = profile
		c.Model = "deepseek/deepseek-v4.1-flash"
		c.Sources = openRouterTestSources()
		c.RouteCrew = func(config.CrewAsk) (crewroute.Decision, error) { return crewroute.Decision{}, nil }
	})

	// Confirm the fixture really triggers health substitution without Google data.
	if got := agent.modelAfterHealth(t.Context(), callPurpose("title"), "anthropic/claude-sonnet-5.5", false); got != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("fixture sanity: modelAfterHealth without Google data = %q, want deepseek/deepseek-v4.1-flash", got)
	}
	// With Google data, health substitution must never move to the disallowed model.
	for _, purpose := range []callPurpose{callPurpose("title"), purposeSummary, purposeTask} {
		if got := agent.modelAfterHealth(t.Context(), purpose, "anthropic/claude-sonnet-5.5", true); got == "deepseek/deepseek-v4.1-flash" {
			t.Errorf("C7 modelAfterHealth(%q, googleData=true) moved to disallowed model %q", purpose, got)
		}
	}
}

type recordingMediaGen struct {
	mu     sync.Mutex
	models []string
}

func (m *recordingMediaGen) GenerateImage(ctx context.Context, req provider.ImageRequest) (*provider.ImageResponse, error) {
	m.mu.Lock()
	m.models = append(m.models, req.Model)
	m.mu.Unlock()
	return &provider.ImageResponse{Data: []provider.GeneratedImage{{Base64: "iVBORw0KGgo=", MediaType: "image/png"}}}, nil
}
func (m *recordingMediaGen) Speak(ctx context.Context, req provider.SpeechRequest) (*provider.SpeechResponse, error) {
	m.mu.Lock()
	m.models = append(m.models, req.Model)
	m.mu.Unlock()
	return &provider.SpeechResponse{Audio: []byte("mp3")}, nil
}
func (m *recordingMediaGen) GenerateMusic(context.Context, provider.MusicRequest) (*provider.MusicResponse, error) {
	return &provider.MusicResponse{Audio: []byte("mp3"), Format: "mp3"}, nil
}
func (m *recordingMediaGen) GenerateVideo(context.Context, provider.VideoRequest) (*provider.VideoResponse, error) {
	return &provider.VideoResponse{Video: []byte("mp4")}, nil
}
func (m *recordingMediaGen) Transcribe(context.Context, provider.TranscriptionRequest) (*provider.TranscriptionResponse, error) {
	return &provider.TranscriptionResponse{Text: "hello"}, nil
}

// C9: Media generation in a chat holding Google data refuses a disallowed
// OpenRouter media model and allows an allowlisted one.
func TestGoogleDataRefusesDisallowedMediaModel(t *testing.T) {
	media := &recordingMediaGen{}
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
		c.Model = "anthropic/claude-sonnet-5.5"
		c.Sources = openRouterTestSources()
		c.Media = media
		c.MediaGoogleSafe = true
		c.MediaRoute = openRouterTestSources().Default()
		c.MediaModel = func(modality string) string {
			if modality == modalityImage {
				return "black-forest-labs/flux.2-pro"
			}
			if modality == modalitySpeech {
				return "elevenlabs/v2"
			}
			return ""
		}
		c.MediaPick = func(_ string, word string) (string, error) {
			return word, nil
		}
	})
	if said, failed := agent.loadCapability("media"); failed {
		t.Fatalf("loading media capability failed: %q", said)
	}
	agent.mu.Lock()
	agent.markGoogleDataLocked()
	agent.mu.Unlock()

	var imgCall ai.ToolCall
	imgCall.Function.Name = "generate_image"
	imgCall.Function.Arguments = `{"prompt":"a red circle"}`
	if res := agent.executeTool(t.Context(), agent.newEpisode(), nil, imgCall, imgCall.Function.Arguments); !res.isError || res.text != googleroute.ChatRefusal {
		t.Fatalf("C9 disallowed image model returned %+v, want ChatRefusal", res)
	}
	var speakCall ai.ToolCall
	speakCall.Function.Name = "speak"
	speakCall.Function.Arguments = `{"text":"hello"}`
	if res := agent.executeTool(t.Context(), agent.newEpisode(), nil, speakCall, speakCall.Function.Arguments); !res.isError || res.text != googleroute.ChatRefusal {
		t.Fatalf("C9 disallowed speech model returned %+v, want ChatRefusal", res)
	}
	if len(media.models) != 0 {
		t.Fatalf("C9 disallowed media models reached client: %v", media.models)
	}

	// An allowlisted media model on OpenRouter is permitted.
	imgCall.Function.Arguments = `{"prompt":"a red circle","model":"google/gemini-3-pro-image-preview"}`
	if res := agent.executeTool(t.Context(), agent.newEpisode(), nil, imgCall, imgCall.Function.Arguments); res.isError {
		t.Fatalf("C9 allowed image model failed: %+v", res)
	}
	if len(media.models) != 1 || media.models[0] != "google/gemini-3-pro-image-preview" {
		t.Fatalf("C9 allowed media models = %v, want [google/gemini-3-pro-image-preview]", media.models)
	}
}
