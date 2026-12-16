package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/approval"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/teams"
)

// stageModel is an OpenAI-shaped endpoint that plays a stage conversation
// from a script: a request carrying `stage_result` on its belt that has seen k
// tool answers is answered with the script's call k, and everything else (the
// turn after the last call, a title, a namer) with "done". The plain script is
// one call to `stage_result`.
type stageModel struct {
	server *httptest.Server
	mu     sync.Mutex
	belts  [][]string
	briefs []string
	models []string
}

// stageCall is one tool call in a stage model's script, its arguments as JSON.
type stageCall struct{ name, args string }

const stageModelReport = `{"done":true,"findings":0,"output":"looked it over"}`

func TestQuotedFactoryRetryDoesNotSendToAnotherModel(t *testing.T) {
	needWholeFence(t)
	const approved = "openai/gpt-4.1"
	root := resolvedTempDir(t)
	work := filepath.Join(root, "work")
	profile := filepath.Join(root, "profile")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv(home.EnvVar, filepath.Join(root, "state"))
	t.Setenv(config.ProfileDirEnv, profile)
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv(factoryPostureEnv, "")
	model := newScriptedStageModel(t)
	t.Setenv("CODEAF_BASE_URL", model.server.URL)
	t.Chdir(work)
	freshEngineProcess(t)
	proc, err := openEngineProcess()
	if err != nil {
		t.Fatal(err)
	}
	launch, err := openV3Launch(proc, engineLaunchOptions(remote.Hello{Version: remote.Version, Workspace: work}, work, ""))
	if err != nil {
		t.Fatal(err)
	}
	if launch.Config.OneModel || appDefaultFallback(profile) == "" || appDefaultFallback(profile) == approved {
		t.Fatal("fixture needs a different fallback and automatic models")
	}
	floor, err := store.Open(filepath.Join(root, "floor"))
	if err != nil {
		t.Fatal(err)
	}
	stage := factory.Stage{Name: "write", Kind: factory.StageChat, On: true}
	failure := &factory.Failure{Step: stage.Name, Code: factory.CodeToolError, Detail: "earlier failure"}
	id, err := floor.Add(t.Context(), factory.Item{
		Title: "Write a greeting", Repo: "work", Tier: factory.TierOwner, Cap: 1,
		Stages: []factory.Stage{stage}, Failure: failure,
		Stream: &factory.Stream{Phases: []factory.Phase{
			{Name: stage.Name, Kind: stage.Kind, Round: 1, State: factory.PhaseFailed, Failure: failure},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := floor.Update(id, func(it *factory.Item) error {
		return factoryrun.RetryFailedStep(it, approved, .2, time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	item, err := floor.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	// A worker must keep the pin after receiving the saved job.
	item = api.ToItem(api.WorkerJob(item))
	maker := factoryStageMaker(floor, work, profile, launch.Config)
	round, err := maker.Open(t.Context(), factoryrun.ConversationSpec{
		Item: item, Name: "write", Dir: work, Brief: "Write a greeting.", Model: approved, VerificationStage: stage.Name,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer round.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := round.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := round.(interface{ SetAutomaticModels(bool) error }).SetAutomaticModels(true); err == nil {
		t.Error("the retry allowed automatic model changes")
	}
	round.(interface{ SetModel(string) }).SetModel("profile/other")
	if got := round.(interface{ Model() string }).Model(); got != approved {
		t.Errorf("the retry changed its approved model to %q", got)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.models) == 0 {
		t.Fatal("there was no provider request")
	}
	for _, got := range model.models {
		if got != approved {
			t.Errorf("provider request used unapproved model %q", got)
		}
	}
}

func TestHostedRetryStageOpensThroughModelDoorWithoutQuoteUnsupported(t *testing.T) {
	needWholeFence(t)
	const orgModel = "org/one-model"
	root := resolvedTempDir(t)
	work := filepath.Join(root, "work")
	profile := filepath.Join(root, "profile")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv(home.EnvVar, filepath.Join(root, "state"))
	t.Setenv(config.ProfileDirEnv, profile)
	t.Setenv("OPENROUTER_API_KEY", "cfs_runner-test-token-000000000000")
	t.Setenv(factoryPostureEnv, "")
	model := newScriptedStageModel(t)
	t.Setenv("CODEAF_BASE_URL", model.server.URL+api.FactoryModelPath)
	t.Chdir(work)
	freshEngineProcess(t)
	proc, err := openEngineProcess()
	if err != nil {
		t.Fatal(err)
	}
	launch, err := openV3Launch(proc, engineLaunchOptions(remote.Hello{Version: remote.Version, Workspace: work}, work, ""))
	if err != nil {
		t.Fatal(err)
	}
	launch.Config.OneModel = true
	launch.Config.Model = orgModel
	floor, err := store.Open(filepath.Join(root, "floor"))
	if err != nil {
		t.Fatal(err)
	}
	stage := factory.Stage{Name: "write", Kind: factory.StageChat, On: true, Model: "wrong/model"}
	failure := &factory.Failure{Step: stage.Name, Code: factory.CodeToolError, Detail: "this provider request has no enforceable quote ceiling"}
	id, err := floor.Add(t.Context(), factory.Item{
		Title: "Write a greeting", Repo: "work", Tier: factory.TierOwner, Cap: 2,
		ModelQuote: &factory.JobModelQuote{ID: "stale", Model: "wrong/model", USD: 0.2},
		Stages:     []factory.Stage{stage}, Failure: failure,
		Stream: &factory.Stream{Phases: []factory.Phase{
			{Name: stage.Name, Kind: stage.Kind, Round: 1, State: factory.PhaseFailed, Failure: failure, RetryModel: "wrong/model"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := floor.Update(id, func(it *factory.Item) error {
		return factoryrun.RetryHostedFailedStep(it, orgModel, time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	item, err := floor.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if item.ModelQuote != nil || item.Cap != 2 || item.Stream.Phases[0].RetryModel != "" {
		t.Fatalf("hosted retry left quote=%v cap=%g retryModel=%q", item.ModelQuote, item.Cap, item.Stream.Phases[0].RetryModel)
	}
	item = api.ToItem(api.WorkerJob(item))
	maker := factoryStageMaker(floor, work, profile, launch.Config)
	round, err := maker.Open(t.Context(), factoryrun.ConversationSpec{
		Item: item, Name: "write", Dir: work, Brief: "Write a greeting.", Model: item.Stages[0].Model, VerificationStage: stage.Name,
	})
	if err != nil {
		t.Fatalf("hosted retry stage failed to open: %v", err)
	}
	defer round.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := round.Wait(ctx); err != nil {
		t.Fatalf("hosted retry stage failed: %v", err)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.models) == 0 {
		t.Fatal("there was no provider request through the model door")
	}
	for _, got := range model.models {
		if got != orgModel {
			t.Errorf("provider request used %q; want %q", got, orgModel)
		}
	}
}

func TestFactoryStageCallsPRBaseSyncThroughTheRealToolBelt(t *testing.T) {
	needWholeFence(t)
	root := resolvedTempDir(t)
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv(home.EnvVar, resolvedTempDir(t))
	t.Setenv(config.ProfileDirEnv, "")
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv(factoryPostureEnv, "")
	model := newScriptedStageModel(t,
		stageCall{"factory_sync_pr_base", "{}"},
		stageCall{"stage_result", `{"done":false,"final":true,"output":"base is ready to test","repair":{"decision":"needs_repair","reason":"checks pending"}}`},
	)
	t.Setenv("CODEAF_BASE_URL", model.server.URL)
	t.Chdir(root)
	freshEngineProcess(t)
	proc, err := openEngineProcess()
	if err != nil {
		t.Fatal(err)
	}
	launch, err := openV3Launch(proc, engineLaunchOptions(remote.Hello{Version: remote.Version, Workspace: root}, root, ""))
	if err != nil {
		t.Fatal(err)
	}
	floor, err := store.Open(filepath.Join(root, "factory"))
	if err != nil {
		t.Fatal(err)
	}
	stage := factory.Stage{Name: factory.FollowPRStep, Kind: factory.StageChat}
	id, err := floor.Add(context.Background(), factory.Item{Title: "Update the PR branch", Repo: "work", Tier: factory.TierOwner, Model: "openai/gpt-4.1", Stages: []factory.Stage{stage}})
	if err != nil {
		t.Fatal(err)
	}
	item, err := floor.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	maker := factoryStageMaker(floor, root, "", launch.Config)
	executor := factoryrun.NewChatExecutor(maker)
	calls := 0
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := executor.Run(ctx, factoryrun.Job{
		Item: item, Stage: stage, Dir: root, Round: 1,
		SyncPRBase: func(context.Context) (string, error) {
			calls++
			return "Base merged locally", nil
		},
	})
	if err != nil || calls != 1 || res.Repair == nil || res.Repair.Reason != "checks pending" {
		t.Fatalf("base sync calls=%d, stage result=%+v, err=%v", calls, res, err)
	}
}

func newStageModel(t *testing.T) *stageModel {
	return newScriptedStageModel(t, stageCall{"stage_result", stageModelReport})
}

func newScriptedStageModel(t *testing.T, script ...stageCall) *stageModel {
	return newStageModelFixture(t, false, script...)
}

func newStageModelFixture(t *testing.T, refuseEffort bool, script ...stageCall) *stageModel {
	t.Helper()
	m := &stageModel{}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A bare 404 is a base with no receipt route, which the provider
		// remembers; a 503 here would retry every receipt for the whole
		// provider.ReceiptWait and hold each agent's close that long.
		if strings.HasSuffix(r.URL.Path, "/generation") {
			http.NotFound(w, r)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.Error(w, "no catalog for a test", http.StatusServiceUnavailable)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var knobs map[string]json.RawMessage
		if err := json.Unmarshal(raw, &knobs); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if refuseEffort && (knobs["reasoning"] != nil || knobs["reasoning_effort"] != nil || knobs["thinking"] != nil) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"This model does not support reasoning","code":400}}`)
			return
		}
		var req struct {
			recordedRequest
			Model string `json:"model"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var belt []string
		for _, tool := range req.Tools {
			belt = append(belt, tool.Function.Name)
		}
		answered := 0
		for _, msg := range req.Messages {
			if msg.Role == "tool" {
				answered++
			}
		}
		var call *stageCall
		if answered < len(script) && strings.Contains(strings.Join(belt, ","), "stage_result") {
			call = &script[answered]
		}
		m.mu.Lock()
		m.models = append(m.models, req.Model)
		if len(belt) > 0 {
			m.belts = append(m.belts, belt)
			m.briefs = append(m.briefs, string(raw))
		}
		m.mu.Unlock()
		if call != nil {
			args, _ := json.Marshal(call.args)
			id := fmt.Sprintf("call-%d", answered+1)
			if req.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte(`data: {"id":"s","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"` + id + `","type":"function","function":{"name":"` + call.name + `","arguments":` + string(args) + `}}]},"finish_reason":null}]}` + "\n\n" +
					`data: {"id":"s","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"","tool_calls":[{"id":"` + id + `","type":"function","function":{"name":"` + call.name + `","arguments":` + string(args) + `}}]},"finish_reason":"tool_calls"}]}`))
			return
		}
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(`data: {"id":"s","choices":[{"index":0,"delta":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`))
	}))
	t.Cleanup(m.server.Close)
	return m
}

// TestAChatStageIsAConversationThatReportsThroughStageResult goes through the
// door the product goes through: the engine process's own launch config is the
// parent, the real maker opens the conversation, the real chat executor runs
// the round, and a model endpoint answers with one `stage_result`. It asserts
// the round's result, the item's team, the conversation's membership in it,
// and that the belt carried the stage verbs and not the card-raising ones.
func TestAChatStageIsAConversationThatReportsThroughStageResult(t *testing.T) {
	needWholeFence(t)
	root := resolvedTempDir(t)
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv(home.EnvVar, filepath.Join(root, "state"))
	t.Setenv(config.ProfileDirEnv, "")
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	model := newStageModel(t)
	t.Setenv("CODEAF_BASE_URL", model.server.URL)
	workspace := filepath.Join(root, "work")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workspace)
	freshEngineProcess(t)
	stageSettle = 20 * time.Millisecond
	t.Cleanup(func() { stageSettle = unattendedRunSettleTick })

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
		Title: "tidy the ledger", Repo: "work", Tier: factory.TierOwner, Model: "openai/gpt-4.1",
		Stages: []factory.Stage{{Name: "review", Kind: factory.StageChat, Ask: "look it over", Until: "done", On: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(id, func(it *factory.Item) error { it.Stream = &factory.Stream{}; return nil }); err != nil {
		t.Fatal(err)
	}
	it, _ := st.Get(id)

	parent := launch.Config
	parent.Model = "profile/default"
	maker := factoryStageMaker(st, workspace, "", parent)
	exec := factoryChatStage(st, "", factoryrun.NewChatExecutor(maker))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := exec.Run(ctx, factoryrun.Job{Item: it, Stage: it.Stages[0], Index: 0, Round: 1, Dir: workspace, Log: func(string) {}})
	if err != nil {
		t.Fatalf("the round failed: %v", err)
	}
	if !res.Done || res.Output != "looked it over" {
		model.mu.Lock()
		t.Logf("belts: %v", model.belts)
		for _, b := range model.briefs {
			if i := strings.Index(b, `"role":"tool"`); i >= 0 {
				t.Logf("tool message: %.800s", b[i:])
			}
			if i := strings.Index(b, `"tool_calls"`); i >= 0 {
				t.Logf("tool calls: %.500s", b[i:])
			}
		}
		model.mu.Unlock()
		t.Fatalf("result = done %v, output %q; want the reported round", res.Done, res.Output)
	}
	if res.Model != it.Model {
		t.Fatalf("stage ran on %q, want job model %q", res.Model, it.Model)
	}
	model.mu.Lock()
	usedRequested := slices.Contains(model.models, it.Model)
	stageRequests := 0
	for _, belt := range model.belts {
		if slices.Contains(belt, "stage_result") {
			stageRequests++
		}
	}
	if stageRequests != 1 {
		t.Errorf("final stage report caused %d model requests; want exactly one", stageRequests)
	}
	model.mu.Unlock()
	if !usedRequested {
		t.Fatal("the requested model never reached the provider")
	}
	if strings.TrimSpace(res.Chat) == "" {
		t.Fatal("the round names no conversation")
	}

	saved, _ := st.Get(id)
	if saved.Stream == nil || saved.Stream.Room == "" {
		t.Fatal("the item's team was not written onto it")
	}
	f, err := teams.Load("")
	if err != nil {
		t.Fatal(err)
	}
	var team *teams.Team
	for i := range f.Teams {
		if f.Teams[i].ID == saved.Stream.Room {
			team = &f.Teams[i]
		}
	}
	if team == nil || team.Name != saved.Ref()+" · tidy the ledger" {
		t.Fatalf("the item's team is %+v", team)
	}
	joined := false
	for _, m := range team.Members {
		if m.File == res.Chat && m.Word == saved.Ref()+" · review" {
			joined = true
		}
	}
	if !joined {
		t.Fatalf("the conversation %s is not in the item's team: %+v", res.Chat, team.Members)
	}

	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.belts) == 0 {
		t.Fatal("the model was never asked anything with a belt")
	}
	belt := strings.Join(model.belts[0], ",")
	for _, verb := range []string{"stage_result", "plan_edit"} {
		if !strings.Contains(belt, verb) {
			t.Errorf("the stage's belt carries no %s: %s", verb, belt)
		}
	}
	for _, verb := range []string{"factory_add", "factory_recipe", "factory_item"} {
		if strings.Contains(belt, verb) {
			t.Errorf("the stage's belt carries %s, which waits on a card nobody answers", verb)
		}
	}
	if !strings.Contains(model.briefs[0], "End by calling stage_result with your final result.") {
		t.Error("the first turn did not carry the stage's brief")
	}
}

// TestAStageConversationWritesInItsCheckout goes through the real maker with
// a model that calls `write` on a file in the checkout before it reports. The
// file is there afterwards, and no tool answer the model was handed is the
// headless gate's refusal: a stage runs at the allow posture.
func TestAStageConversationWritesInItsCheckout(t *testing.T) {
	needWholeFence(t)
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
	target := filepath.Join(workspace, "NOTES.md")
	writeArgs, _ := json.Marshal(map[string]string{"path": target, "content": "written by the stage\n"})
	model := newScriptedStageModel(t, stageCall{"write", string(writeArgs)}, stageCall{"stage_result", stageModelReport})
	t.Setenv("CODEAF_BASE_URL", model.server.URL)
	t.Chdir(workspace)
	freshEngineProcess(t)
	stageSettle = 20 * time.Millisecond
	t.Cleanup(func() { stageSettle = unattendedRunSettleTick })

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

	maker := factoryStageMaker(st, workspace, "", launch.Config)
	exec := factoryChatStage(st, "", factoryrun.NewChatExecutor(maker))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := exec.Run(ctx, factoryrun.Job{Item: it, Stage: it.Stages[0], Index: 0, Round: 1, Dir: workspace, Log: func(string) {}})
	if err != nil {
		t.Fatalf("the round failed: %v", err)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	for _, brief := range model.briefs {
		if strings.Contains(brief, "no resolver is attached") {
			t.Fatalf("the stage's write was refused by the headless gate: %.600s", brief[strings.Index(brief, "no resolver"):])
		}
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "written by the stage\n" {
		t.Fatalf("the stage's file = %q, %v", got, err)
	}
	if !res.Done {
		t.Fatalf("the round did not report done: %+v", res)
	}
}

// TestAStagesAllowIsNotNarrowedByThePersonsRows: the person's rows ask about
// write and refuse bash, and a stage's allow gate still allows both, while
// internal/approval's critical-command floor still holds under it. The same
// rows through the ordinary headless gate do narrow, which is what makes the
// first half mean something.
func TestAStagesAllowIsNotNarrowedByThePersonsRows(t *testing.T) {
	profile := t.TempDir()
	rows, _ := json.Marshal(map[string]any{
		config.KeyToolApprovalMode: "prompt",
		config.KeyToolApprovals:    "write:prompt, bash:deny",
	})
	if err := os.WriteFile(filepath.Join(profile, "config.json"), rows, 0o600); err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	plain := v3ApprovalGate{workspace: workspace, profileDir: profile, headless: true}
	gate := stageApprovalGate{rows: &plain, posture: session.PostureAllow}
	write := json.RawMessage(`{"path":"x.go","content":"package x"}`)

	narrowed, _, err := plain.Build(session.PostureAllow)
	if err != nil {
		t.Fatal(err)
	}
	if d := narrowed.Check("write", write); d.Action == approval.ActionAllow {
		t.Fatalf("the person's rows did not narrow --yolo's gate (%+v); this test proves nothing", d)
	}

	policy, guardian, err := gate.Build(session.PostureAllow)
	if err != nil {
		t.Fatal(err)
	}
	if guardian {
		t.Error("the stage's allow gate stood the guardian up")
	}
	if d := policy.Check("write", write); d.Action != approval.ActionAllow {
		t.Errorf("a stage's write = %+v, want allow", d)
	}
	if d := policy.CheckBash("go test ./..."); d.Action != approval.ActionAllow {
		t.Errorf("a stage's go test = %+v, want allow", d)
	}
	if d := policy.CheckBash("rm -rf /var/tmp/victim"); d.Action != approval.ActionPrompt {
		t.Error("the critical-command floor did not hold under a stage's allow")
	}
	if d := policy.Check("stage_result", json.RawMessage(`{}`)); d.Action != approval.ActionAllow {
		t.Errorf("stage_result = %+v", d)
	}
}

func TestStageAllowPolicyReuse(t *testing.T) {
	gate := stageApprovalGate{posture: session.PostureAllow}
	first, _, err := gate.Build(session.PostureAllow)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := gate.Build(session.PostureAllow)
	if err != nil || first != again {
		t.Errorf("unchanged factory allow rebuilt its policy: %v", err)
	}
	allocs := testing.AllocsPerRun(100, func() {
		if _, _, err := gate.Build(session.PostureAllow); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Errorf("unchanged factory allow allocated %.0f times per decision, want 0", allocs)
	}
}

// TestTheStagePosturePinIsRegisteredAndRead: allow unless a posture word pins
// another, and the pin is on the plumbing list.
func TestTheStagePosturePinIsRegisteredAndRead(t *testing.T) {
	if !slices.Contains(config.OperatorEnvPins, factoryPostureEnv) {
		t.Fatalf("%s is not registered in internal/config's settings.go", factoryPostureEnv)
	}
	for value, want := range map[string]string{"": "allow", "ask": "ask", " Deny ": "deny", "yolo": "allow", "guardian": "guardian"} {
		t.Setenv(factoryPostureEnv, value)
		if got := factoryStagePosture(); got != want {
			t.Errorf("%s=%q gives %q, want %q", factoryPostureEnv, value, got, want)
		}
	}
}

func TestFactoryStageRecoversUnsupportedEffort(t *testing.T) {
	needWholeFence(t)
	root := resolvedTempDir(t)
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv(home.EnvVar, filepath.Join(root, "state"))
	t.Setenv(config.ProfileDirEnv, "")
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	model := newStageModelFixture(t, true, stageCall{"stage_result", stageModelReport})
	t.Setenv("CODEAF_BASE_URL", model.server.URL)
	workspace := filepath.Join(root, "work")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workspace)
	freshEngineProcess(t)
	stageSettle = 20 * time.Millisecond
	t.Cleanup(func() { stageSettle = unattendedRunSettleTick })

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
		Title: "tidy the ledger", Repo: "work", Tier: factory.TierOwner, Model: "openai/gpt-4.1", Effort: "high",
		Stages: []factory.Stage{{Name: "review", Kind: factory.StageChat, Ask: "look it over", Until: "done", On: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(id, func(it *factory.Item) error { it.Stream = &factory.Stream{}; return nil }); err != nil {
		t.Fatal(err)
	}
	it, _ := st.Get(id)

	parent := launch.Config
	parent.Model = "profile/default"
	parent.OneModel = true
	parent.SupportsParameter = nil
	parent.ReasoningProfile = nil
	maker := factoryStageMaker(st, workspace, "", parent)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conv, err := maker.Open(ctx, factoryrun.ConversationSpec{Item: it, Name: "review", Dir: workspace, Model: it.Model, Effort: "high", Brief: "Look it over."})
	if err != nil {
		t.Fatal(err)
	}
	defer conv.Close()
	if err := conv.Wait(ctx); err != nil {
		t.Fatalf("Factory stage conversation failed on unsupported effort: %v", err)
	}
}
