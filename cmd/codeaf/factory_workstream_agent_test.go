package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/provider"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/stated"
)

type agentTestDoor struct {
	mu    sync.Mutex
	pages []string
}

func (d *agentTestDoor) Workstream(context.Context) (factory.OrgWorkstream, error) {
	return factory.OrgWorkstream{Name: "Webhook reliability", Stage: "building"}, nil
}
func (d *agentTestDoor) WritePage(_ context.Context, page, title, body string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pages = append(d.pages, title+":"+body)
	return "made the page \"" + title + "\"", nil
}
func (d *agentTestDoor) Decide(context.Context, string) (string, error) { return "proposed", nil }

// THE SERVER'S AGENT IS THE ENGINE'S OWN CONVERSATION, run with the
// organization's key and the workstream's one tool, and the web's two reading
// hands beside it (finding #38). The model is asked with that key and offered
// those tools alone, and told it can look things up; its call reaches the
// workstream through the door; its steps and answer are reported; and what it
// spent is answered.
func TestTheServerAgentIsASessionWithTheOrgKeyAndOneTool(t *testing.T) {
	var mu sync.Mutex
	var auth []string
	var tools [][]string
	var toldWeb []bool
	calls := 0
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.Unmarshal(raw, &req)
		answered := false
		for _, m := range req.Messages {
			answered = answered || m.Role == "tool"
		}
		mu.Lock()
		calls++
		auth = append(auth, r.Header.Get("Authorization"))
		var names []string
		for _, tool := range req.Tools {
			names = append(names, tool.Function.Name)
		}
		if len(names) > 0 {
			tools = append(tools, names)
			toldWeb = append(toldWeb, strings.Contains(string(raw), "You can look things up on the web") && !strings.Contains(string(raw), "use the web"))
		}
		mu.Unlock()
		delta, finish := map[string]any{"content": "Made the runbook."}, "stop"
		if len(req.Tools) > 0 && !answered {
			args := `{"ask":"new","title":"Runbook","body":"Page someone."}`
			delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call-1", "type": "function",
				"function": map[string]string{"name": session.WorkstreamPagesTool, "arguments": args}}}}
			finish = "tool_calls"
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": delta}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":%q}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.02}}\n\ndata: [DONE]\n\n", chunk, finish)
	}))
	t.Cleanup(model.Close)
	saved := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = model.URL
	t.Cleanup(func() { factoryWorkstreamAgentBase = saved })

	door := &agentTestDoor{}
	var steps []string
	run := factoryWorkstreamAgent(nil, nil)
	end, err := run(t.Context(), serve.AgentTurn{Workstream: "ws_1", Name: "Webhook reliability", Turn: "turn_1", Asker: "mia",
		Text: "Write a runbook.", Key: "sk-or-v1-organization", Dir: t.TempDir(), Door: door,
		Step: func(kind, text, tool string, failed bool) { steps = append(steps, kind+"|"+tool+"|"+text) }})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	// Besides the turn's own two calls, the conversation makes its small
	// side calls (one model for every call); every one carries the key.
	if len(tools) != 2 {
		t.Fatalf("the turn called the model with tools %d times (%v) of %d calls", len(tools), tools, calls)
	}
	for i, got := range auth {
		if got != "Bearer sk-or-v1-organization" {
			t.Fatalf("call %d authorized as %q", i, got)
		}
	}
	for i, names := range tools {
		if strings.Join(names, ",") != session.WorkstreamPagesTool+",web_search,web_fetch" {
			t.Fatalf("call %d offered %v (all %v, door %v, steps %q)", i, names, tools, door.pages, steps)
		}
		if !toldWeb[i] {
			t.Fatalf("call %d offered the web but its prompt did not say so, or still said it cannot use the web", i)
		}
	}
	if strings.Join(door.pages, ";") != "Runbook:Page someone." {
		t.Fatalf("the door saw %v", door.pages)
	}
	if len(steps) != 2 || !strings.HasPrefix(steps[0], api.AgentEntryStep+"|"+session.WorkstreamPagesTool+"|made the page Runbook") || steps[1] != api.AgentEntryAgent+"||Made the runbook." {
		t.Fatalf("steps %q", steps)
	}
	if end.USD < 0.039 || end.USD > 0.041 {
		t.Fatalf("spent %v, want 0.04", end.USD)
	}
}

// THE SERVER AGENT ALWAYS NAMES A MODEL SOURCE. An unset CODEAF_BASE_URL used
// to hand the provider client an empty base URL, which it refuses, so every
// server turn failed with "provider base URL is required" on a server started
// without the variable (film defect D9). Unset means OpenRouter; set means the
// operator's own proxy.
func TestTheServerAgentDefaultsToOpenRouterWhenNoBaseURLIsSet(t *testing.T) {
	t.Setenv("CODEAF_BASE_URL", "")
	if got := factoryWorkstreamAgentBaseURL(); got != config.DefaultBaseURL || got == "" {
		t.Fatalf("base URL with no variable = %q, want %q", got, config.DefaultBaseURL)
	}
	t.Setenv("CODEAF_BASE_URL", " https://proxy.example/v1 ")
	if got := factoryWorkstreamAgentBaseURL(); got != "https://proxy.example/v1" {
		t.Fatalf("base URL with the variable = %q, want the operator's proxy", got)
	}
}

// agentWorkTestDoor is a server door that also keeps the workstream's tasks
// and files, as the real one has since #2687.
type agentWorkTestDoor struct {
	agentTestDoor
	work []string
}

func (d *agentWorkTestDoor) Work(_ context.Context, tool string, args json.RawMessage) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.work = append(d.work, tool+" "+string(args))
	return `{"said":"The Ask \"Which tagline?\" waits on santosh."}`, nil
}

// THE ORGANIZATION'S AFI CAN RAISE AN ASK (live2 E6). On 073b2a469 the server's
// agent carried workstream_pages alone, so a conflict on an organization could
// not ask anyone. The real runner, given a door that keeps work, offers the
// model every ws_* tool beside workstream_pages (never ws_chats, which only a
// laptop that holds the chats answers), its ws_task_update with an ask reaches
// the door, and the prompt carries the workstream rules with their wording
// rule. Who may answer that Ask, one person and not another, is the server's
// own rule, pinned in serve's TestServerAgentKeepsWorkAsTasks with three people.
func TestTheServerAgentWithWorkCarriesTheTaskToolsAndRaisesAnAsk(t *testing.T) {
	var mu sync.Mutex
	var tools [][]string
	var system string
	ask := `{"task":"tk_1","ask":{"title":"Which tagline?","options":[{"label":"Fresh daily","recommended":true},{"label":"Picked this morning"}]}}`
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.Unmarshal(raw, &req)
		answered := false
		mu.Lock()
		for _, m := range req.Messages {
			answered = answered || m.Role == "tool"
			if m.Role == "system" && len(req.Tools) > 0 {
				system += string(m.Content)
			}
		}
		var names []string
		for _, tool := range req.Tools {
			names = append(names, tool.Function.Name)
		}
		if len(names) > 0 {
			tools = append(tools, names)
		}
		mu.Unlock()
		delta, finish := map[string]any{"content": "Asked santosh which tagline."}, "stop"
		if len(req.Tools) > 0 && !answered {
			delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call-1", "type": "function",
				"function": map[string]string{"name": session.WSTaskUpdateTool, "arguments": ask}}}}
			finish = "tool_calls"
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": delta}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":%q}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.01}}\n\ndata: [DONE]\n\n", chunk, finish)
	}))
	t.Cleanup(model.Close)
	saved := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = model.URL
	t.Cleanup(func() { factoryWorkstreamAgentBase = saved })

	door := &agentWorkTestDoor{}
	run := factoryWorkstreamAgent(nil, nil)
	if _, err := run(t.Context(), serve.AgentTurn{Workstream: "ws_1", Name: "Pantry", Turn: "turn_1", Asker: "mia",
		Text: "Ask santosh which tagline the launch post uses.", Key: "sk-or-v1-organization", Dir: t.TempDir(), Door: door,
		Step: func(string, string, string, bool) {}}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(tools) == 0 {
		t.Fatal("the model was never offered a tool")
	}
	offered := strings.Join(tools[0], ",")
	for _, want := range []string{session.WorkstreamPagesTool, session.WSTasksTool, session.WSTaskCreateTool, session.WSTaskUpdateTool, session.WSTaskCommentTool} {
		if !strings.Contains(","+offered+",", ","+want+",") {
			t.Errorf("the server's Afi is not offered %s (offered %s)", want, offered)
		}
	}
	if strings.Contains(offered, "ws_chats") {
		t.Errorf("the server's Afi is offered ws_chats, which no server answers")
	}
	if len(door.work) != 1 || door.work[0] != session.WSTaskUpdateTool+" "+ask {
		t.Fatalf("the door saw %q", door.work)
	}
	if !strings.Contains(system, "Decisions is the first row in Files") || !strings.Contains(system, "Never write an id") {
		t.Errorf("the server's prompt lacks the wording rule")
	}
}

func TestTheServerAgentConsultsCrewHelperBeforeManager(t *testing.T) {
	var helper, manager atomic.Bool
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
			Tools []json.RawMessage `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "You are a crew helper") {
			helper.Store(true)
			if len(req.Tools) != 0 || len(req.Messages) != 2 || req.Messages[1].Content != "Plan the release." {
				t.Errorf("helper received %+v", req)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Verify the rollout metrics.\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.03}}\n\ndata: [DONE]\n\n")
			return
		}
		if len(req.Tools) > 0 && len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "Verify the rollout metrics.") {
			manager.Store(true)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"The rollout metrics are in the plan.\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.02}}\n\ndata: [DONE]\n\n")
	}))
	defer model.Close()
	saved := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = model.URL
	t.Cleanup(func() { factoryWorkstreamAgentBase = saved })

	run := factoryWorkstreamAgent(nil, nil)
	end, err := run(t.Context(), serve.AgentTurn{Workstream: "ws_1", Name: "Release", Turn: "turn_1", Asker: "mia",
		Text: "Plan the release.", Key: "sk-or-v1-organization", Dir: t.TempDir(), Door: &agentTestDoor{},
		Agent: &serve.AgentPersona{Name: "Release crew", Instructions: "Plan the release.", Helper: "Review rollout metrics."},
		Step:  func(string, string, string, bool) {}})
	if err != nil {
		t.Fatal(err)
	}
	if !helper.Load() || !manager.Load() || end.USD < 0.049 || end.USD > 0.051 {
		t.Fatalf("helper called=%t manager used advice=%t spend=%v", helper.Load(), manager.Load(), end.USD)
	}
}

type sourceStampedFactoryDoor struct {
	serve.AgentDoor
	key string
}

func (d *sourceStampedFactoryDoor) ProjectSourceSessionKey(context.Context) (string, error) {
	return d.key, nil
}

func TestHostedSourcePolicyRefusesStalePacketsAndLaterDispatch(t *testing.T) {
	ctx := context.Background()
	door := &sourceStampedFactoryDoor{key: "current"}
	before := "before"
	turn := serve.AgentTurn{Door: door, SourceScopeKey: &before}
	run := factoryWorkstreamAgent(nil, nil)
	if _, err := run(ctx, turn); err == nil || !strings.Contains(err.Error(), "source scope changed") {
		t.Fatalf("stale task packet admission = %v", err)
	}

	key, canDispatch, err := factoryProjectSourceGuard(ctx, serve.AgentTurn{Door: door})
	if err != nil || key != "current" || canDispatch == nil || canDispatch(ctx) != nil {
		t.Fatalf("current source policy could not be pinned: %q (%v)", key, err)
	}
	door.key = "tightened"
	if err := canDispatch(ctx); err == nil || !strings.Contains(err.Error(), "source scope changed") {
		t.Fatalf("later dispatch used stale scope: %v", err)
	}
}

func TestScopedHostedTurnsDoNotReplayEarlierSourceText(t *testing.T) {
	var second, allowlisted atomic.Bool
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "Second scoped prompt") {
			second.Store(true)
			if strings.Contains(string(body), "First scoped prompt") {
				t.Error("second scoped turn replayed the first turn's text")
			}
			if !strings.Contains(string(body), `"name":"web_search"`) || !strings.Contains(string(body), `"name":"web_fetch"`) {
				t.Error("a page-only history scope removed the web tools")
			}
		}
		if strings.Contains(string(body), "Allowlisted prompt") {
			allowlisted.Store(true)
			if strings.Contains(string(body), `"name":"web_search"`) || strings.Contains(string(body), `"name":"web_fetch"`) {
				t.Error("the source allowlist did not remove the web tools")
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"cost\":0.01}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(model.Close)
	t.Setenv("CODEAF_BASE_URL", model.URL)
	run := factoryWorkstreamAgent(nil, nil)
	turn := serve.AgentTurn{Workstream: "ws_1", Name: "Project", Asker: "mia",
		Key: "sk-or-v1-organization", Dir: t.TempDir(),
		Door: &sourceStampedFactoryDoor{AgentDoor: &agentTestDoor{}, key: "scope"},
		Step: func(string, string, string, bool) {}}
	for i, prompt := range []string{"First scoped prompt", "Second scoped prompt", "Allowlisted prompt"} {
		if i == 2 {
			turn.SourceAllowlisted = true
			turn.Door.(*sourceStampedFactoryDoor).key = "allowlisted"
		}
		turn.Turn = fmt.Sprintf("turn_%d", i)
		turn.Text = prompt
		if _, err := run(t.Context(), turn); err != nil {
			t.Fatal(err)
		}
	}
	if !second.Load() || !allowlisted.Load() {
		t.Fatal("the page-scoped and allowlisted turns did not both reach the configured test provider")
	}
}

// THE ORGANIZATION'S PROJECT CHAT ANSWERS ON THE MODEL THE HOST WAS TOLD TO USE
// (live round 5): a Team host started with --one-model --model and a saved chat
// model answered an organization project chat on the built-in default instead,
// because the server agent read neither the launch's pin nor the saved choice,
// and a profile with no key of its own fell through to the bottom rung. The
// pin wins, as it does for every factory text call; without one, the saved
// choice is honoured before the built-in default.
func TestTheServerAgentAnswersOnTheHostsConfiguredModel(t *testing.T) {
	const pinned, saved = "deepseek/deepseek-v4.1-flash", "deepseek/deepseek-v4.1-pro"
	var mu sync.Mutex
	var asked []string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&req) == nil && req.Model != "" {
			mu.Lock()
			asked = append(asked, req.Model)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello.\"}}]}\n\n"+
			"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.001}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(model.Close)
	base := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = model.URL
	t.Cleanup(func() { factoryWorkstreamAgentBase = base })
	t.Setenv(home.EnvVar, t.TempDir())
	t.Setenv(config.ModelEnv, "")
	noKey := func() (config.Config, error) { return config.Config{}, config.ErrNoAPIKey }
	answeredOn := func(t *testing.T) []string {
		t.Helper()
		mu.Lock()
		asked = nil
		mu.Unlock()
		run := factoryWorkstreamAgent(nil, noKey)
		if _, err := run(t.Context(), serve.AgentTurn{Workstream: "ws_1", Name: "Organization Model", Turn: "turn_1", Asker: "mia",
			Text: "Say hello.", Key: "sk-or-v1-organization", Dir: t.TempDir(), Door: &agentTestDoor{}, Step: func(string, string, string, bool) {}}); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
	if err := config.WriteChatModel(config.ProfileDir(), saved); err != nil {
		t.Fatal(err)
	}

	resetFactoryParent(t, session.Config{})
	setFactoryModelPin(pinned, true)
	if got := answeredOn(t); len(got) == 0 || slices.ContainsFunc(got, func(m string) bool { return m != pinned }) {
		t.Fatalf("under the host's one-model pin the chat asked %q; want only %q", got, pinned)
	}

	resetFactoryParent(t, session.Config{})
	if got := answeredOn(t); len(got) == 0 || slices.ContainsFunc(got, func(m string) bool { return m != saved }) {
		t.Fatalf("with no pin the chat asked %q; want the saved choice %q", got, saved)
	}
}

// A TEAM HOST WHOSE ONLY KEY IS THE ORGANIZATION'S STILL ANSWERS ON ITS
// CODEAF_MODEL (review of live round 5): the server's profile holds no key,
// so its settings never load, and with no pin, no factory default and no
// saved choice every unpinned surface — the project chat, Afi's brief and
// Library recall — fell to the built-in default past the model the host was
// started with.
func TestUnpinnedOrganizationSurfacesAnswerOnTheHostsCodeafModel(t *testing.T) {
	const named = "deepseek/deepseek-v4.1-flash"
	var mu sync.Mutex
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/endpoints") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":{"endpoints":[{"pricing":{"prompt":"0.0000001","completion":"0.0000004"}}]}}`)
			return
		}
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":[{"id":%q,"name":"Flash","context_length":131072,"pricing":{"prompt":"0.0000001","completion":"0.0000004"},"architecture":{"input_modalities":["text"],"output_modalities":["text"]}}]}`, named)
			return
		}
		var req struct {
			Model string `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&req) == nil && req.Model != "" {
			mu.Lock()
			asked = append(asked, req.Model)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello.\"}}]}\n\n"+
			"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.001}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	base := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = server.URL
	t.Cleanup(func() { factoryWorkstreamAgentBase = base })
	t.Setenv(home.EnvVar, t.TempDir())
	t.Setenv(config.ModelEnv, named)
	resetFactoryParent(t, session.Config{})
	noKey := func() (config.Config, error) { return config.Config{}, config.ErrNoAPIKey }

	run := factoryWorkstreamAgent(nil, noKey)
	if _, err := run(t.Context(), serve.AgentTurn{Workstream: "ws_1", Name: "Organization Model", Turn: "turn_1", Asker: "mia",
		Text: "Say hello.", Key: "sk-or-v1-organization", Dir: t.TempDir(), Door: &agentTestDoor{}, Step: func(string, string, string, bool) {}}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	chat := append([]string(nil), asked...)
	mu.Unlock()
	if len(chat) == 0 || slices.ContainsFunc(chat, func(m string) bool { return m != named }) {
		t.Fatalf("the project chat asked %q; want only the host's %q", chat, named)
	}
	if got := factoryWorkstreamAgentModel(nil, noKey, home.Dir()); got != named {
		t.Fatalf("Afi's brief would answer on %q; want %q", got, named)
	}
	recall, _, err := factoryOrgRecallModel(nil, home.Dir())(t.Context(), "sk-or-v1-organization")
	if err != nil || recall.Model != named {
		t.Fatalf("Library recall = %q, %v; want %q", recall.Model, err, named)
	}
}

// ONE MODEL MEANS ONE MODEL (live round 6). A host launched with --one-model
// --model runs every text call on its pin, including a turn that names its
// own model through a plan: the turn is sent to the pin. A quote is priced on
// the pin when it is made, so an approved quote naming another model is
// refused for a new quote, never moved onto the pin (live round 9).
func TestAOneModelPinWinsOverAModelATurnNames(t *testing.T) {
	const pin, other = "deepseek/deepseek-v4.1-flash", "acme/other-model"
	var mu sync.Mutex
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/endpoints") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":{"endpoints":[{"pricing":{"prompt":"0.0000001","completion":"0.0000004"}}]}}`)
			return
		}
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			row := `{"id":%q,"name":%q,"context_length":131072,"pricing":{"prompt":%q,"completion":%q},"architecture":{"input_modalities":["text"],"output_modalities":["text"]}}`
			fmt.Fprintf(w, `{"data":[`+row+`,`+row+`]}`, pin, "Flash", "0.0000001", "0.0000004", other, "Other", "0.00001", "0.00004")
			return
		}
		var req struct {
			Model string `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&req) == nil && req.Model != "" {
			mu.Lock()
			asked = append(asked, req.Model)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello.\"}}]}\n\n"+
			"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.001}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	base := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = server.URL
	t.Cleanup(func() { factoryWorkstreamAgentBase = base })
	t.Setenv(home.EnvVar, t.TempDir())
	resetFactoryParent(t, session.Config{Model: pin, OneModel: true})
	noKey := func() (config.Config, error) { return config.Config{}, config.ErrNoAPIKey }

	// A quote or a plan is priced on the pin, never on the model it names.
	priced, err := factoryPricedTextModel(t.Context(), home.Dir(), "sk-or-v1-organization", other)
	if err != nil || priced.ID != pin {
		t.Fatalf("a quote naming %s is priced on %q (%v); want the pin %s", other, priced.ID, err, pin)
	}
	run := factoryWorkstreamAgent(nil, noKey)
	turn := func(id string, quote *provider.QuoteBudget) error {
		_, err := run(t.Context(), serve.AgentTurn{Workstream: "ws_1", Name: "Organization Model", Turn: id, Asker: "mia",
			Text: "Say hello.", Model: other, Quote: quote, Key: "sk-or-v1-organization", Dir: t.TempDir(), Door: &agentTestDoor{}, Step: func(string, string, string, bool) {}})
		return err
	}
	if err := turn("turn_1", nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	sent := append([]string(nil), asked...)
	mu.Unlock()
	if len(sent) == 0 || slices.ContainsFunc(sent, func(m string) bool { return m != pin }) {
		t.Fatalf("a turn naming %s asked %q; want only the pin %s", other, sent, pin)
	}
	// A quote is priced on the pin when it is made, so an approved quote that
	// names another model was approved before the pin moved. It is refused
	// and asks for a new quote; it is never rewritten onto the pin.
	quote := &provider.QuoteBudget{ID: "q_1", Model: other, USD: 1}
	err = turn("turn_2", quote)
	if words, ok := stated.Words(err); !ok || !strings.Contains(words, "new quote") {
		t.Fatalf("a quote naming %s under the pin %s answered %v; want a stated refusal asking for a new quote", other, pin, err)
	}
	if quote.Model != other || quote.PromptPerMillion != 0 || quote.USD != 1 {
		t.Fatalf("the approved quote was rewritten to %q at %v per million prompt tokens, ceiling %v; want %s as approved", quote.Model, quote.PromptPerMillion, quote.USD, other)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != len(sent) {
		t.Fatalf("the refused quote still asked %q", asked[len(sent):])
	}
}

func TestFactoryOrgModelsListsTextModelsWithoutKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[
			{"id":"anthropic/claude-sonnet-4.5","name":"Claude Sonnet 4.5","context_length":200000,"pricing":{"prompt":"0.000003","completion":"0.000015"},"architecture":{"input_modalities":["text","image"],"output_modalities":["text"]}},
			{"id":"openrouter/auto","name":"Auto","pricing":{"prompt":"-1","completion":"-1"},"architecture":{"input_modalities":["text"],"output_modalities":["text"]}},
			{"id":"vendor/painter","name":"Painter","context_length":32000,"pricing":{"prompt":"0.000001","completion":"0.000002"},"architecture":{"input_modalities":["text"],"output_modalities":["image"]}},
			{"id":"openai/whisper-large-v3","name":"Whisper","pricing":{"prompt":"0.000001","completion":"0.000002"},"architecture":{"input_modalities":["audio"],"output_modalities":["text"]}}
		]}`)
	}))
	t.Cleanup(server.Close)
	base := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = server.URL
	t.Cleanup(func() { factoryWorkstreamAgentBase = base })

	models, err := factoryOrgModels(t.TempDir())(t.Context(), "")
	if err != nil {
		t.Fatalf("factoryOrgModels with empty key: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("got %d text models %+v, want 2", len(models), models)
	}
	if models[0].ID != "anthropic/claude-sonnet-4.5" || models[0].Name != "Claude Sonnet 4.5" || models[0].ContextLength != 200000 ||
		models[0].PromptUSDPerMTok == nil || *models[0].PromptUSDPerMTok != 3 ||
		models[0].CompletionUSDPerMTok == nil || *models[0].CompletionUSDPerMTok != 15 {
		t.Fatalf("first model = %+v", models[0])
	}
	if models[1].ID != "openrouter/auto" || models[1].PromptUSDPerMTok != nil || models[1].CompletionUSDPerMTok != nil || models[1].ContextLength != 0 {
		t.Fatalf("auto model = %+v, want nil prices and zero context", models[1])
	}
}
