package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/Agent-Field/codeaf/internal/taxonomy"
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
	const refusal = "Gmail and Calendar only work through OpenRouter with zero data retention, or with a model on your own computer. Switch models to use them."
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
	const refusal = "This chat contains Gmail or Calendar content, so it can only continue through OpenRouter with zero data retention, or with a model on your own computer."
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

func assertOpenRouterZDRBody(t *testing.T, raw []byte, label string) {
	t.Helper()
	var req map[string]json.RawMessage
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatalf("%s invalid request JSON: %v", label, err)
	}
	var prefs map[string]json.RawMessage
	if err := json.Unmarshal(req["provider"], &prefs); err != nil {
		t.Fatalf("%s missing provider prefs: %s", label, raw)
	}
	if string(prefs["zdr"]) != "true" || string(prefs["data_collection"]) != `"deny"` {
		t.Fatalf("%s provider = %s, want zdr=true and data_collection=deny", label, req["provider"])
	}
}

// C1, C2, C6, C7: OpenRouter chats holding Google data proceed on any model
// (DeepSeek, Qwen, openrouter/auto, ~alias, :suffix, Claude) and every request
// carries provider.zdr == true and data_collection == "deny"; non-Google chats
// omit zdr; local routes accept any model and omit zdr.
func TestGoogleDataOpenRouterAnyModelAndZDR(t *testing.T) {
	httpClient, sentBodies := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
		return http.StatusOK, `{"model":` + string(body["model"]) + `,"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`
	})
	wireClient, err := provider.NewClient(provider.Config{
		SourceID:   modelsource.DefaultID,
		APIKey:     "sk-or-test-key",
		BaseURL:    "https://openrouter.ai/api/v1",
		Model:      "deepseek/deepseek-v4.1-flash",
		Routing:    provider.StaticRouting(provider.RoutingSimple),
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := newTestAgentWithConfig(t, Config{
		Workspace:          t.TempDir(),
		Model:              "deepseek/deepseek-v4.1-flash",
		Sources:            openRouterTestSources(),
		DeterministicNames: true,
	}, wireClient)
	if err != nil {
		t.Fatal(err)
	}

	ctx := provider.WithoutStream(t.Context())
	msgs := []ai.Message{textMessage("user", "hello")}

	// C7: No Google data -> data_collection=deny, no zdr key.
	if _, _, err := agent.completeWithNamedModel(ctx, purposeTurn, msgs, "deepseek/deepseek-v4.1-flash"); err != nil {
		t.Fatalf("C7 untainted OpenRouter request failed: %v", err)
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
		t.Fatalf("C7 data_collection = %s, want deny", prefs["data_collection"])
	}
	if _, hasZDR := prefs["zdr"]; hasZDR {
		t.Fatalf("C7 non-Google request unexpectedly carried zdr: %s", req["provider"])
	}

	// Mark chat as holding Google data.
	agent.mu.Lock()
	agent.markGoogleDataLocked()
	agent.mu.Unlock()

	// C1, C2: Any OpenRouter model succeeds and carries provider.zdr == true and data_collection == "deny".
	for _, allowed := range []string{
		"deepseek/deepseek-v4.1-flash",
		"qwen/qwen3-coder",
		"openrouter/auto",
		"~deepseek/deepseek-v4.1-flash",
		"deepseek/deepseek-v4.1-flash:free",
		"anthropic/claude-sonnet-5.5",
	} {
		before := len(sentBodies())
		if _, _, err := agent.completeWithNamedModel(ctx, purposeTurn, msgs, allowed); err != nil {
			t.Fatalf("C1 OpenRouter model %q failed: %v", allowed, err)
		}
		after := sentBodies()
		if len(after) != before+1 {
			t.Fatalf("C1 OpenRouter model %q sent %d requests, want 1", allowed, len(after)-before)
		}
		assertOpenRouterZDRBody(t, after[len(after)-1], "C2 "+allowed)
	}

	// C6: Local routes (Ollama on localhost, custom source on private address,
	// OpenRouter on local host) accept any model and omit zdr.
	for _, local := range []struct {
		name  string
		route modelsource.Connected
		model string
	}{
		{"ollama localhost", modelsource.Connected{Source: modelsource.Source{ID: "ollama", Written: "ollama", KeyOptional: true}, Address: "http://localhost:11434/v1"}, "ollama/deepseek-r1"},
		{"custom private", modelsource.Connected{Source: modelsource.Source{ID: "custom-local", Written: "local", KeyOptional: true}, Address: "http://10.9.2.3:8080/v1"}, "local/qwen3-coder"},
		{"openrouter local", modelsource.Connected{Source: modelsource.Source{ID: modelsource.DefaultID, Written: "openrouter", KeyOptional: true}, Address: "http://127.0.0.1:9000/v1"}, "deepseek/deepseek-v4.1-flash"},
	} {
		t.Run(local.name, func(t *testing.T) {
			localHTTP, localBodies := fakeOpenRouterHTTP(t, nil)
			localClient, err := provider.NewClient(provider.Config{
				SourceID:    local.route.Source.ID,
				BaseURL:     local.route.Address,
				Direct:      local.route.Source.ID != modelsource.DefaultID,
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
				t.Fatalf("C6 local route %s refused model %q: %v", local.name, local.model, err)
			}
			sent := localBodies()
			if len(sent) != 1 {
				t.Fatalf("C6 local route sent %d requests, want 1", len(sent))
			}
			if strings.Contains(string(sent[0]), `"zdr"`) {
				t.Fatalf("C6 local route %s unexpectedly sent zdr: %s", local.name, sent[0])
			}
		})
	}
}

// C1, C5: Gmail and Calendar tools stay on the belt and run on any OpenRouter
// model (DeepSeek V4.1 Flash, openrouter/auto, Claude), while direct providers
// remain refused with ToolRefusal and stay off the belt.
func TestGoogleToolsOnOpenRouterAnyModel(t *testing.T) {
	hub := &fakeHub{connected: true, transport: &stubTransport{answer: `{"messages":[]}`}}
	recorder := &blockRecorder{steps: []step{
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("deepseek-or"), nil },
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("auto-or"), nil },
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("direct"), nil },
	}}
	sources := modelsource.NewSet(
		modelsource.Connected{Source: modelsource.DefaultSource("https://openrouter.ai/api/v1"), Address: "https://openrouter.ai/api/v1", Key: "sk-or-test-key"},
		modelsource.Connected{Source: modelsource.Source{ID: "deepseek", Written: "deepseek-direct"}, Address: "https://api.deepseek.com/v1", Key: "ds-key"},
	)
	agent, _ := newTestAgent(t, recorder, func(c *Config) {
		c.Model = "deepseek/deepseek-v4.1-flash"
		c.Sources = sources
		c.connectHub = hub
	})
	if _, err := agent.armFamily(agent.familyTools(googleStatus())); err != nil {
		t.Fatal(err)
	}

	var call ai.ToolCall
	call.Function.Name, call.Function.Arguments = "gmail_search", `{"query":"invoice"}`

	// C1: DeepSeek V4.1 Flash and openrouter/auto on OpenRouter carry Google tools and run them.
	for stepIdx, model := range []string{"deepseek/deepseek-v4.1-flash", "openrouter/auto"} {
		agent.SetModel(model)
		if ev, failed := firstOfKind(collect(t, mustSubmit(t, agent, "hello")), EventError); failed {
			t.Fatalf("C1 untainted turn on %s failed: %v", model, ev.Err)
		}
		if _, present := recorder.blockAt(t, stepIdx)["gmail_search"]; !present {
			t.Fatalf("C1 gmail_search missing from belt on OpenRouter model %s", model)
		}
		if res := agent.executeTool(t.Context(), agent.newEpisode(), nil, call, `{}`); res.isError {
			t.Fatalf("C1 gmail_search failed on OpenRouter model %s: %+v", model, res)
		}
	}
	if hub.transport.calls() != 2 {
		t.Fatalf("C1 OpenRouter models ran %d Google API calls, want 2", hub.transport.calls())
	}

	// C5: Direct provider refuses with ToolRefusal and removes Google tools from the belt.
	agent.SetModel("deepseek-direct/deepseek-chat")
	if res := agent.executeTool(t.Context(), agent.newEpisode(), nil, call, `{}`); res.text != googleroute.ToolRefusal || !res.isError {
		t.Fatalf("C5 direct provider gmail_search = %+v, want ToolRefusal", res)
	}
	if hub.transport.calls() != 2 {
		t.Fatalf("C5 direct provider ran unexpected Google API call (total %d)", hub.transport.calls())
	}
	if ev, failed := firstOfKind(collect(t, mustSubmit(t, agent, "hello direct")), EventError); failed {
		t.Fatalf("C5 untainted turn on direct provider failed: %v", ev.Err)
	}
	for name := range googleFamily {
		if _, present := recorder.blockAt(t, 2)[name]; present {
			t.Errorf("C5 %s left on the belt for direct provider", name)
		}
	}
}

// C2, C4: Model hops in a chat holding Google data move to DeepSeek V4.1 Flash
// on OpenRouter (with ZDR), skip direct-provider fallbacks, and stop with
// ChatRefusal when only direct-provider fallbacks remain.
func TestGoogleDataModelHopFallbacks(t *testing.T) {
	t.Run("moves to DeepSeek on OpenRouter with ZDR", func(t *testing.T) {
		var tried []string
		httpClient, sentBodies := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
			var m string
			_ = json.Unmarshal(body["model"], &m)
			tried = append(tried, m)
			if m == "anthropic/claude-sonnet-5.5" {
				return http.StatusNotFound, `{"error":{"message":"No endpoints found for anthropic/claude-sonnet-5.5."}}`
			}
			return http.StatusOK, `{"model":"deepseek/deepseek-v4.1-flash","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"answered by deepseek"}}],"usage":{"prompt_tokens":10,"completion_tokens":3}}`
		})
		wireClient, err := provider.NewClient(provider.Config{
			SourceID:   modelsource.DefaultID,
			APIKey:     "sk-or-test-key",
			BaseURL:    "https://openrouter.ai/api/v1",
			Model:      "anthropic/claude-sonnet-5.5",
			Fallbacks:  []string{"deepseek/deepseek-v4.1-flash"},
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
			t.Fatalf("C4 hop failed instead of moving to DeepSeek on OpenRouter: %v", ev.Err)
		}
		if len(tried) == 0 || tried[len(tried)-1] != "deepseek/deepseek-v4.1-flash" {
			t.Fatalf("C4 tried = %v, want last model deepseek/deepseek-v4.1-flash", tried)
		}
		bodies := sentBodies()
		assertOpenRouterZDRBody(t, bodies[len(bodies)-1], "C2/C4 hopped DeepSeek request")
	})

	t.Run("skips direct provider fallback and lands on OpenRouter", func(t *testing.T) {
		var tried []string
		httpClient, sentBodies := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
			var m string
			_ = json.Unmarshal(body["model"], &m)
			tried = append(tried, m)
			if m == "anthropic/claude-sonnet-5.5" {
				return http.StatusNotFound, `{"error":{"message":"No endpoints found for anthropic/claude-sonnet-5.5."}}`
			}
			return http.StatusOK, `{"model":"deepseek/deepseek-v4.1-flash","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"answered by deepseek on openrouter"}}],"usage":{"prompt_tokens":10,"completion_tokens":3}}`
		})
		sources := modelsource.NewSet(
			modelsource.Connected{Source: modelsource.DefaultSource("https://openrouter.ai/api/v1"), Address: "https://openrouter.ai/api/v1", Key: "sk-or-test-key"},
			modelsource.Connected{Source: modelsource.Source{ID: "deepseek", Written: "deepseek-direct"}, Address: "https://api.deepseek.com/v1", Key: "ds-key"},
			modelsource.Connected{Source: modelsource.Source{ID: "qwen", Written: "qwen-direct"}, Address: "https://dashscope.aliyuncs.com/compatible-mode/v1", Key: "q-key"},
		)
		wireClient, err := provider.NewClient(provider.Config{
			SourceID:   modelsource.DefaultID,
			APIKey:     "sk-or-test-key",
			BaseURL:    "https://openrouter.ai/api/v1",
			Model:      "anthropic/claude-sonnet-5.5",
			Fallbacks:  []string{"deepseek-direct/deepseek-chat", "deepseek/deepseek-v4.1-flash"},
			Routing:    provider.StaticRouting(provider.RoutingSimple),
			HTTPClient: httpClient,
		})
		if err != nil {
			t.Fatal(err)
		}
		agent, err := newTestAgentWithConfig(t, Config{
			Workspace:          t.TempDir(),
			Model:              "anthropic/claude-sonnet-5.5",
			Sources:            sources,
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
			t.Fatalf("C4 hop failed instead of skipping direct fallbacks: %v", ev.Err)
		}
		for _, m := range tried {
			if strings.Contains(m, "direct") {
				t.Fatalf("C4 sent request to direct fallback %q (tried=%v)", m, tried)
			}
		}
		if len(tried) == 0 || tried[len(tried)-1] != "deepseek/deepseek-v4.1-flash" {
			t.Fatalf("C4 tried = %v, want last model deepseek/deepseek-v4.1-flash", tried)
		}
		bodies := sentBodies()
		assertOpenRouterZDRBody(t, bodies[len(bodies)-1], "C2/C4 fallback after skipping direct")
	})

	t.Run("only direct fallbacks ends with ChatRefusal", func(t *testing.T) {
		var tried []string
		httpClient, _ := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
			var m string
			_ = json.Unmarshal(body["model"], &m)
			tried = append(tried, m)
			return http.StatusNotFound, `{"error":{"message":"No endpoints found for anthropic/claude-sonnet-5.5."}}`
		})
		sources := modelsource.NewSet(
			modelsource.Connected{Source: modelsource.DefaultSource("https://openrouter.ai/api/v1"), Address: "https://openrouter.ai/api/v1", Key: "sk-or-test-key"},
			modelsource.Connected{Source: modelsource.Source{ID: "deepseek", Written: "deepseek-direct"}, Address: "https://api.deepseek.com/v1", Key: "ds-key"},
			modelsource.Connected{Source: modelsource.Source{ID: "z-ai", Written: "z-ai"}, Address: "https://api.z.ai/api/paas/v4", Key: "z-key"},
		)
		wireClient, err := provider.NewClient(provider.Config{
			SourceID:   modelsource.DefaultID,
			APIKey:     "sk-or-test-key",
			BaseURL:    "https://openrouter.ai/api/v1",
			Model:      "anthropic/claude-sonnet-5.5",
			Fallbacks:  []string{"deepseek-direct/deepseek-chat", "z-ai/glm-5"},
			Routing:    provider.StaticRouting(provider.RoutingSimple),
			HTTPClient: httpClient,
		})
		if err != nil {
			t.Fatal(err)
		}
		agent, err := newTestAgentWithConfig(t, Config{
			Workspace:          t.TempDir(),
			Model:              "anthropic/claude-sonnet-5.5",
			Sources:            sources,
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
			t.Fatalf("C4 only-direct fallbacks ended with %+v, want ChatRefusal", ev)
		}
		for _, m := range tried {
			if strings.Contains(m, "direct") || strings.HasPrefix(m, "z-ai/") {
				t.Fatalf("C4 sent request to direct fallback %q (tried=%v)", m, tried)
			}
		}
	})
}

// C1, C5: Crew seats and health substitution in a chat holding Google data allow
// DeepSeek V4.1 Flash on OpenRouter and still refuse a direct provider.
func TestGoogleDataCrewSeatAndHealthSubOnOpenRouter(t *testing.T) {
	profile := t.TempDir()
	openRouterDS := crewroute.Pick{Seat: crewroute.Worker, Model: "deepseek/deepseek-v4.1-flash", Provider: "openrouter", Send: "deepseek/deepseek-v4.1-flash", Kind: crewroute.Metered}
	allowed := crewroute.Pick{Seat: crewroute.Worker, Model: "anthropic/claude-sonnet-5.5", Provider: "openrouter", Send: "anthropic/claude-sonnet-5.5", Kind: crewroute.Metered}
	config.LogCrewRoute(profile, "standing", crewroute.Decision{Crew: []crewroute.Pick{openRouterDS}}, "", "", crewroute.Worker, openRouterDS, "", time.Time{})
	config.LogCrewRoute(profile, "failed", crewroute.Decision{Crew: []crewroute.Pick{allowed}}, "", "", crewroute.Worker, allowed, string(provider.RouteQuota), time.Now().Add(time.Hour))

	sources := modelsource.NewSet(
		modelsource.Connected{Source: modelsource.DefaultSource("https://openrouter.ai/api/v1"), Address: "https://openrouter.ai/api/v1", Key: "sk-or-test-key"},
		modelsource.Connected{Source: modelsource.Source{ID: "deepseek", Written: "deepseek-direct"}, Address: "https://api.deepseek.com/v1", Key: "ds-key"},
	)
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
		c.ProfileDir = profile
		c.Model = "deepseek/deepseek-v4.1-flash"
		c.Sources = sources
		c.RouteCrew = func(config.CrewAsk) (crewroute.Decision, error) { return crewroute.Decision{}, nil }
	})
	agent.mu.Lock()
	agent.markGoogleDataLocked()
	agent.mu.Unlock()

	// C1: Health substitution can move to DeepSeek V4.1 Flash on OpenRouter.
	if got := agent.modelAfterHealth(t.Context(), purposeTask, "anthropic/claude-sonnet-5.5", true); got != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("C1 modelAfterHealth(googleData=true) = %q, want deepseek/deepseek-v4.1-flash", got)
	}
	// C1: Crew seat route gate accepts DeepSeek V4.1 Flash on OpenRouter.
	if err := agent.config.googleRouteGate(t.Context(), "deepseek/deepseek-v4.1-flash", "deepseek/deepseek-v4.1-flash"); err != nil {
		t.Fatalf("C1 crew googleRouteGate refused OpenRouter DeepSeek: %v", err)
	}
	// C5: Crew seat route gate refuses a direct provider.
	if err := agent.config.googleRouteGate(t.Context(), "deepseek-direct/deepseek-chat", "deepseek-direct/deepseek-chat"); !isGoogleRouteRefusal(err) {
		t.Fatalf("C5 crew googleRouteGate allowed direct provider: %v", err)
	}

	// C5: Health substitution never moves to a direct provider.
	directProfile := t.TempDir()
	directPick := crewroute.Pick{Seat: crewroute.Worker, Model: "deepseek-direct/deepseek-chat", Provider: "deepseek", Send: "deepseek-direct/deepseek-chat", Kind: crewroute.Metered}
	config.LogCrewRoute(directProfile, "standing", crewroute.Decision{Crew: []crewroute.Pick{directPick}}, "", "", crewroute.Worker, directPick, "", time.Time{})
	config.LogCrewRoute(directProfile, "failed", crewroute.Decision{Crew: []crewroute.Pick{allowed}}, "", "", crewroute.Worker, allowed, string(provider.RouteQuota), time.Now().Add(time.Hour))
	directAgent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
		c.ProfileDir = directProfile
		c.Model = "anthropic/claude-sonnet-5.5"
		c.Sources = sources
		c.RouteCrew = func(config.CrewAsk) (crewroute.Decision, error) { return crewroute.Decision{}, nil }
	})
	if got := directAgent.modelAfterHealth(t.Context(), purposeTask, "anthropic/claude-sonnet-5.5", true); got == "deepseek-direct/deepseek-chat" {
		t.Fatalf("C5 modelAfterHealth(googleData=true) moved to direct provider %q", got)
	}
}

// C1, C2, C5: Media generation in a chat holding Google data proceeds on any
// OpenRouter media model and sends provider.zdr == true and data_collection == "deny";
// a direct-provider media route stays refused with ChatRefusal.
func TestGoogleDataMediaAnyOpenRouterModel(t *testing.T) {
	httpClient, sentBodies := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
		if _, isSpeech := body["input"]; isSpeech {
			return http.StatusOK, "mp3-bytes"
		}
		return http.StatusOK, `{"data":[{"b64_json":"aW1hZ2U="}]}`
	})
	mediaClient, err := provider.NewMediaClient(provider.Config{
		SourceID:   modelsource.DefaultID,
		APIKey:     "sk-or-test-key",
		BaseURL:    "https://openrouter.ai/api/v1",
		Model:      "black-forest-labs/flux.2-pro",
		Routing:    provider.StaticRouting(provider.RoutingSimple),
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
		c.Model = "deepseek/deepseek-v4.1-flash"
		c.Sources = openRouterTestSources()
		c.Media = mediaClient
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
	if res := agent.executeTool(t.Context(), agent.newEpisode(), nil, imgCall, imgCall.Function.Arguments); res.isError {
		t.Fatalf("C1 OpenRouter image model failed: %+v", res)
	}
	var speakCall ai.ToolCall
	speakCall.Function.Name = "speak"
	speakCall.Function.Arguments = `{"text":"hello"}`
	if res := agent.executeTool(t.Context(), agent.newEpisode(), nil, speakCall, speakCall.Function.Arguments); res.isError {
		t.Fatalf("C1 OpenRouter speech model failed: %+v", res)
	}
	bodies := sentBodies()
	if len(bodies) != 2 {
		t.Fatalf("C2 expected 2 media requests, got %d", len(bodies))
	}
	for i, raw := range bodies {
		assertOpenRouterZDRBody(t, raw, "C2 media request")
		_ = i
	}

	// C5: Direct-provider media route is still refused with ChatRefusal and sends nothing.
	directAgent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
		c.Model = "deepseek/deepseek-v4.1-flash"
		c.Sources = openRouterTestSources()
		c.Media = mediaClient
		c.MediaGoogleSafe = true
		c.MediaRoute = modelsource.Connected{Source: modelsource.Source{ID: "deepseek", Written: "deepseek"}, Address: "https://api.deepseek.com/v1", Key: "ds-key"}
		c.MediaModel = func(string) string { return "black-forest-labs/flux.2-pro" }
	})
	if said, failed := directAgent.loadCapability("media"); failed {
		t.Fatalf("loading media capability failed: %q", said)
	}
	directAgent.mu.Lock()
	directAgent.markGoogleDataLocked()
	directAgent.mu.Unlock()
	if res := directAgent.executeTool(t.Context(), directAgent.newEpisode(), nil, imgCall, imgCall.Function.Arguments); !res.isError || res.text != googleroute.ChatRefusal {
		t.Fatalf("C5 direct media route returned %+v, want ChatRefusal", res)
	}
	if len(sentBodies()) != 2 {
		t.Fatalf("C5 direct media route sent an unexpected request")
	}
}

// C3: When send-time ZDR enforcement fails closed (provider.ErrGoogleZDRRequired),
// the chat turn stops immediately and surfaces the plain sentence to the user,
// never a generic network failure or retry wrapper.
func TestGoogleDataZDRFailClosedReachesUser(t *testing.T) {
	calls := 0
	completer := &replyCompleter{answer: func(context.Context, []ai.Message, ai.Request) (*ai.Response, error) {
		calls++
		return nil, provider.ErrGoogleZDRRequired
	}}
	agent, _ := newTestAgent(t, completer, func(c *Config) {
		c.Model = "deepseek/deepseek-v4.1-flash"
		c.Sources = openRouterTestSources()
	})
	agent.mu.Lock()
	agent.markGoogleDataLocked()
	agent.mu.Unlock()

	ev, failed := firstOfKind(collect(t, mustSubmit(t, agent, "check my mail")), EventError)
	if !failed || ev.Err == nil {
		t.Fatalf("C3 expected turn error, got %+v", ev)
	}
	if !errors.Is(ev.Err, provider.ErrGoogleZDRRequired) || ev.Err.Error() != provider.ErrGoogleZDRRequired.Error() {
		t.Fatalf("C3 user saw %q, want %q", ev.Err.Error(), provider.ErrGoogleZDRRequired.Error())
	}
	if calls != 1 {
		t.Fatalf("C3 fail-closed turn retried %d times, want 1 attempt", calls)
	}
	verdict := taxonomy.Classify(wireEvidence(provider.ErrGoogleZDRRequired, 1), taxonomy.Limits{}.Floored())
	for _, ended := range []error{
		endingWords(provider.ErrGoogleZDRRequired, verdict, "OpenRouter", ""),
		transportFailure(provider.ErrGoogleZDRRequired, verdict, "deepseek/deepseek-v4.1-flash", 1, nil, "OpenRouter", ""),
	} {
		if ended.Error() != provider.ErrGoogleZDRRequired.Error() {
			t.Fatalf("C3 terminal ending = %q, want %q", ended.Error(), provider.ErrGoogleZDRRequired.Error())
		}
	}
}

// C1, C2, C8: Document reads in a chat holding Google data never invoke the
// cloudflare-ai or mistral-ocr plugins — only local extraction and the native
// rung (with provider.zdr = true and data_collection = "deny") are used — and
// end with a plain sentence when those cannot read the file. Without Google
// data the plugin rungs are unchanged.
func TestGoogleDataDocumentReadNoPluginsAndZDR(t *testing.T) {
	t.Run("native succeeds on DeepSeek with ZDR and never calls plugins", func(t *testing.T) {
		var engines []string
		httpClient, sentBodies := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
			var decoded struct {
				Plugins []struct {
					PDF struct {
						Engine string `json:"engine"`
					} `json:"pdf"`
				} `json:"plugins"`
			}
			_ = json.Unmarshal(body["plugins"], &decoded.Plugins)
			if len(decoded.Plugins) > 0 {
				engines = append(engines, decoded.Plugins[0].PDF.Engine)
			}
			return http.StatusOK, `{"model":"deepseek/deepseek-v4.1-flash","choices":[{"message":{"content":"Invoice #42 from Acme Corp, total $125.00 due net 30."}}],"usage":{"prompt_tokens":10,"completion_tokens":8}}`
		})
		wireClient, err := provider.NewClient(provider.Config{
			SourceID:   modelsource.DefaultID,
			APIKey:     "sk-or-test-key",
			BaseURL:    "https://openrouter.ai/api/v1",
			Model:      "deepseek/deepseek-v4.1-flash",
			Routing:    provider.StaticRouting(provider.RoutingSimple),
			HTTPClient: httpClient,
		})
		if err != nil {
			t.Fatal(err)
		}
		workspace := t.TempDir()
		dropFile(t, workspace, "scan.pdf", scannedPDF())
		agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
			c.Workspace = workspace
			c.Model = "deepseek/deepseek-v4.1-flash"
			c.Sources = openRouterTestSources()
			c.DocumentEngine = "auto"
		})
		agent.docs.once.Do(func() { agent.docs.parser = wireClient })
		agent.mu.Lock()
		agent.markGoogleDataLocked()
		agent.mu.Unlock()

		text, isErr, err := agent.readDocument(t.Context(), "scan.pdf", "", nil, nil)
		if err != nil || isErr || !strings.Contains(text, "Invoice #42") {
			t.Fatalf("C1/C8 readDocument with Google data = (%q, isErr=%v, err=%v)", text, isErr, err)
		}
		if len(engines) != 1 || engines[0] != string(provider.DocumentParseNative) {
			t.Fatalf("C8 engines tried = %v, want [native]", engines)
		}
		bodies := sentBodies()
		if len(bodies) != 1 {
			t.Fatalf("C2 expected 1 OpenRouter document request, got %d", len(bodies))
		}
		assertOpenRouterZDRBody(t, bodies[0], "C2 document read")
	})

	t.Run("native failure skips plugins and ends with plain Google-data sentence", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			filename string
			data     []byte
			engine   string
		}{
			{"auto scanned pdf", "scan.pdf", scannedPDF(), "auto"},
			{"auto office docx", "letter.docx", []byte("PK\x03\x04fake-docx"), "auto"},
			{"pinned cloudflare-ai", "scan.pdf", scannedPDF(), "free"},
			{"pinned mistral-ocr", "scan.pdf", scannedPDF(), "ocr"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				parser := &scriptedParser{err: errors.New("native model cannot read file")}
				agent, workspace := newDocumentAgent(t, parser, nil, func(c *Config) {
					c.DocumentEngine = tc.engine
				})
				dropFile(t, workspace, tc.filename, tc.data)
				agent.mu.Lock()
				agent.markGoogleDataLocked()
				agent.mu.Unlock()

				text, isErr, err := agent.readDocument(t.Context(), tc.filename, "", nil, nil)
				if err != nil || !isErr {
					t.Fatalf("C8 %s expected tool error, got (%q, isErr=%v, err=%v)", tc.name, text, isErr, err)
				}
				reqs := parser.requests()
				for _, req := range reqs {
					if req.Engine == provider.DocumentParseCloudflare || req.Engine == provider.DocumentParseMistralOCR {
						t.Fatalf("C8 %s invoked forbidden plugin rung %q (reqs=%v)", tc.name, req.Engine, reqs)
					}
				}
				if (tc.engine == "free" || tc.engine == "ocr") && len(reqs) != 0 {
					t.Fatalf("C8 %s should not call any parser when only plugins were requested, reqs=%v", tc.name, reqs)
				}
				if !strings.Contains(text, "Gmail or Calendar content") {
					t.Fatalf("C8 %s error = %q, want plain sentence naming Gmail or Calendar content", tc.name, text)
				}
			})
		}
	})

	t.Run("local PDF rung still works with Google data", func(t *testing.T) {
		parser := &scriptedParser{err: errors.New("should not be called")}
		agent, workspace := newDocumentAgent(t, parser, nil, nil)
		dropFile(t, workspace, "text.pdf", threePageTextPDF())
		agent.mu.Lock()
		agent.markGoogleDataLocked()
		agent.mu.Unlock()

		text, isErr, err := agent.readDocument(t.Context(), "text.pdf", "", nil, nil)
		if err != nil || isErr || !strings.Contains(text, "first page words") {
			t.Fatalf("C8 local PDF with Google data = (%q, isErr=%v, err=%v)", text, isErr, err)
		}
		if len(parser.requests()) != 0 {
			t.Fatalf("C8 local PDF reached billed parser: %v", parser.requests())
		}
	})

	t.Run("without Google data plugin rungs are unchanged", func(t *testing.T) {
		parser := &scriptedParser{
			answers: map[provider.DocumentParseEngine]string{
				provider.DocumentParseMistralOCR: "Scanned page extracted cleanly by OCR with plenty of characters.",
			},
		}
		agent, workspace := newDocumentAgent(t, parser, nil, nil)
		dropFile(t, workspace, "scan.pdf", scannedPDF())

		text, isErr, err := agent.readDocument(t.Context(), "scan.pdf", "", nil, nil)
		if err != nil || isErr || !strings.Contains(text, "mistral-ocr rung") {
			t.Fatalf("C8 non-Google readDocument = (%q, isErr=%v, err=%v)", text, isErr, err)
		}
		reqs := parser.requests()
		if len(reqs) != 3 || reqs[0].Engine != provider.DocumentParseNative || reqs[1].Engine != provider.DocumentParseCloudflare || reqs[2].Engine != provider.DocumentParseMistralOCR {
			t.Fatalf("C8 non-Google rungs = %v, want [native cloudflare-ai mistral-ocr]", reqs)
		}
	})
}

// C10: When OpenRouter answers a Google-data request with a data-policy/ZDR
// refusal (model has no zero-retention host), the user sees a clear ending
// explaining that no provider promises not to keep or train on their data and
// telling them to switch models with /model, with no model list.
func TestGoogleDataNoZDRHostEnding(t *testing.T) {
	for _, tc := range []struct {
		name    string
		message string
	}{
		{"data policy ZDR", "No endpoints found matching your data policy (Zero Data Retention)."},
		{"zero data retention phrase", "No endpoints found that support Zero Data Retention."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			httpClient, sentBodies := fakeOpenRouterHTTP(t, func(body map[string]json.RawMessage) (int, string) {
				return http.StatusNotFound, `{"error":{"message":"` + tc.message + `","code":404}}`
			})
			wireClient, err := provider.NewClient(provider.Config{
				SourceID:   modelsource.DefaultID,
				APIKey:     "sk-or-test-key",
				BaseURL:    "https://openrouter.ai/api/v1",
				Model:      "deepseek/no-zdr-model",
				Routing:    provider.StaticRouting(provider.RoutingSimple),
				HTTPClient: httpClient,
			})
			if err != nil {
				t.Fatal(err)
			}
			agent, err := newTestAgentWithConfig(t, Config{
				Workspace:          t.TempDir(),
				Model:              "deepseek/no-zdr-model",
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
			if !failed || ev.Err == nil {
				t.Fatalf("C10 expected turn error, got %+v", ev)
			}
			if ev.Err.Error() != dataPolicyEnding {
				t.Fatalf("C10 user saw %q, want %q", ev.Err.Error(), dataPolicyEnding)
			}
			if strings.Contains(ev.Err.Error(), "Claude") || strings.Contains(ev.Err.Error(), "Gemini") {
				t.Fatalf("C10 ending must not list model families: %q", ev.Err.Error())
			}
			bodies := sentBodies()
			if len(bodies) == 0 {
				t.Fatal("C10 expected at least one request to OpenRouter")
			}
			assertOpenRouterZDRBody(t, bodies[0], "C10 no-ZDR-host request")
		})
	}
}
