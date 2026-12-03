//go:build e2e

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/cell/celltest"
	cellstoretest "github.com/Agent-Field/codeaf/internal/cellstore/celltest"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/identity"
	"github.com/Agent-Field/codeaf/internal/syncsetup"
)

const chatsLiveModel = "deepseek/deepseek-v4.1-flash-1017"

func chatStartLiveModel(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	if os.Getenv("CODEAF_LIVE_CHAT_START") != "1" {
		t.Skip("set CODEAF_LIVE_CHAT_START=1 to verify with OpenRouter")
	}
	if liveFactoryKey == "" {
		t.Fatal("the configured OpenRouter key is unavailable")
	}
	upstream, err := url.Parse(config.DefaultBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodPost {
			raw, err := io.ReadAll(io.LimitReader(req.Body, 8<<20))
			var ask struct {
				Model  string   `json:"model"`
				Models []string `json:"models"`
			}
			if err != nil || json.Unmarshal(raw, &ask) != nil || ask.Model != chatsLiveModel || len(ask.Models) != 0 || calls.Add(1) > 8 {
				t.Errorf("unexpected live model request to %s using %q", req.URL.Path, ask.Model)
				http.Error(w, "unexpected live model request", http.StatusBadRequest)
				return
			}
			req.Body = io.NopCloser(bytes.NewReader(raw))
		}
		req.Host = upstream.Host
		proxy.ServeHTTP(w, req)
	}))
	t.Cleanup(server.Close)
	return server.URL, &calls
}

func TestLiveRemoteChatStartsOnItsOnlyHolder(t *testing.T) {
	if os.Getenv("CODEAF_LIVE_CHAT_START") != "1" {
		t.Skip("set CODEAF_LIVE_CHAT_START=1 to verify with OpenRouter")
	}
	if liveFactoryKey == "" {
		t.Fatal("the configured OpenRouter key is unavailable")
	}
	celltest.RequireEngine(t)
	wakeEnvironment(t, e2TempDir(t))
	t.Setenv("CODEAF_BASE_URL", config.DefaultBaseURL)
	t.Setenv("OPENROUTER_API_KEY", liveFactoryKey)
	t.Setenv("CODEAF_REMOTE_CONTROL", "on")
	t.Setenv("CODEAF_REMOTE_ROAD", "relay")
	t.Setenv(syncsetup.URLVar, appSyncRelay(t).URL)
	t.Setenv(syncsetup.IntervalVar, "50")
	cellstoretest.EngineDir(t)

	originDir, holderDir := home.Dir(), e2TempDir(t)
	id, err := identity.Ensure(originDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := identity.Adopt(holderDir, id, false); err != nil {
		t.Fatal(err)
	}
	settings := map[string]any{
		config.KeyTaskModelsMode: "one", config.KeyTaskModelsOne: chatsLiveModel,
		config.KeyChatModel: chatsLiveModel, "models.roles": "", "models.fallbacks": "",
		"tools.approvalMode": "ask", "models.tiers.low": chatsLiveModel, "models.tiers.high": chatsLiveModel,
		"models.tiers.reflex": chatsLiveModel, "models.tiers.mastermind": chatsLiveModel,
		"models.tiers.worker": chatsLiveModel, "task.model": chatsLiveModel,
	}
	for dir, label := range map[string]string{originDir: "Origin", holderDir: "Holder"} {
		if err := os.WriteFile(filepath.Join(dir, "config.json"), e2JSON(settings), 0600); err != nil {
			t.Fatal(err)
		}
		s := appDeviceSync(t, dir)
		if err := syncsetup.PutOwnDevice(t.Context(), s.Dir, s.Identity, s.Device, label); err != nil {
			t.Fatal(err)
		}
	}
	origin := appDeviceSync(t, originDir)
	holder := appDeviceSync(t, holderDir)
	start := func(dir string) *e2App {
		return e2StartAppWithSetup(t, dir, func(app *e2App) {
			machineCall[appwire.Empty](t, app.w, "keys.set", map[string]any{"provider": "openrouter", "key": liveFactoryKey})
			machineCall[appwire.ChatsResult](t, app.w, "chats.list", struct{}{})
		})
	}
	dest, src := start(holderDir), start(originDir)
	on, off := true, false
	permit := appwire.DevicePermitParams{ID: origin.Device.ID(), Watch: &off, Drive: &on}
	machineCall[appwire.DevicePermitResult](t, dest.w, "devices.permit", permit)

	deadline := time.Now().Add(20 * time.Second)
	for {
		rows := machineCall[appwire.DevicesResult](t, src.w, "devices.list", struct{}{})
		eligible := false
		for _, row := range rows.Devices.Devices {
			eligible = eligible || row.ID == holder.Device.ID() && row.GrantsType != nil && *row.GrantsType
		}
		if eligible {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("destination did not publish its Type grant: %+v", rows)
		}
		time.Sleep(100 * time.Millisecond)
	}

	workspace := e2TempDir(t)
	picked := filepath.Join(e2TempDir(t), "note.txt")
	const fileText = "This is the attached file."
	if err := os.WriteFile(picked, []byte(fileText), 0600); err != nil {
		t.Fatal(err)
	}
	ask := appwire.ChatStartParams{Destination: holder.Device.ID(), Model: chatsLiveModel, Text: "Reply with only the word in the pasted text."}
	plain := machineCall[appwire.ChatStartResult](t, src.w, "chats.start", ask)
	ask.Folder = workspace
	ask.Attachments = []appwire.AttachSource{{Kind: "file", Path: picked}, {Kind: "paste", Text: "PAPAYA"}}
	quote := machineCall[appwire.ChatStartResult](t, src.w, "chats.start", ask)
	if plain.Estimate == nil || quote.Estimate == nil || quote.Estimate.USD <= plain.Estimate.USD {
		t.Fatalf("holder estimate = %+v, origin estimate = %+v", quote, plain)
	}
	ask.Approval = quote.Estimate.Approval
	permit.Drive = &off
	machineCall[appwire.DevicePermitResult](t, dest.w, "devices.permit", permit)
	transfer := appChatStartTransfer{ChatStartPayload: ChatStartPayload(ask)}
	local, err := forwardLocalChatStart(t.Context(), holderDir, origin.Device.ID(), transfer)
	if err != nil || local.Error == nil || local.Error.Code != appwire.CodeConflict {
		t.Fatalf("local receiver revoked Type start = %+v, %v", local, err)
	}
	if _, failed := src.w.call("chats.start", ask); failed == nil || failed.Code != appwire.CodeConflict {
		t.Fatalf("revoked Type start: %v", failed)
	}
	permit.Drive = &on
	machineCall[appwire.DevicePermitResult](t, dest.w, "devices.permit", permit)
	if err := os.WriteFile(picked, []byte("edited after the quote"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, failed := src.w.call("chats.start", ask); failed == nil || failed.Code != appwire.CodeConflict {
		t.Fatalf("changed upload start: %v", failed)
	}
	if err := os.WriteFile(picked, []byte(fileText), 0600); err != nil {
		t.Fatal(err)
	}
	got := machineCall[appwire.ChatStartResult](t, src.w, "chats.create", ask)
	replayed := machineCall[appwire.ChatStartResult](t, src.w, "chats.start", ask)
	if got.Cell == "" || replayed.Cell != got.Cell {
		t.Fatalf("start = %+v, retry = %+v", got, replayed)
	}
	rows := machineCall[appwire.ChatsResult](t, src.w, "chats.list", struct{}{})
	if len(rows.Chats) != 1 || rows.Chats[0].Cell != got.Cell || rows.Chats[0].Here || rows.Chats[0].Seen.Device != holder.Device.ID() || rows.Chats[0].Seen.Fence == 0 {
		t.Fatalf("origin inventory: %+v", rows)
	}
	dest.wait(t, func(frame e2Frame) bool {
		var done appwire.TurnDone
		if frame.Event != appwire.EventTurnDone || json.Unmarshal(frame.Data, &done) != nil || done.Agent != got.Cell {
			return false
		}
		if !done.OK || done.Usage == nil || done.Usage.CostUSD <= 0 || done.Usage.CostUSD > quote.Estimate.USD*1.25 {
			t.Fatalf("remote first turn failed: %s", frame.Data)
		}
		return true
	})
	entries := machineCall[appwire.EntriesResult](t, dest.w, "agents.entries", appwire.IDParams{ID: got.Cell})
	var answered, attached bool
	for _, row := range entries.Entries {
		if row.Kind == appwire.EntryAnswer && strings.Contains(row.Text, "PAPAYA") {
			answered = true
		}
		if row.Kind == appwire.EntryUser && len(row.Attachments) == 2 {
			file := row.Attachments[0].Path
			got, err := os.ReadFile(file)
			if err != nil || string(got) != fileText || file == picked || filepath.Base(filepath.Dir(file)) != "attachments" {
				t.Fatalf("destination did not keep the actual uploaded attachment: %v", err)
			}
			attached = true
		}
	}
	agents := machineCall[struct{ Agents []appwire.Agent }](t, dest.w, "agents.list", struct{}{})
	for _, agent := range agents.Agents {
		if agent.ID == got.Cell && agent.Workspace == appCanonical(workspace) && answered && attached {
			return
		}
	}
	t.Fatalf("holder did not run with the selected folder and attachments: answer=%t attachment=%t", answered, attached)
}

func TestLiveNamedAgentCommentModelRunsForOneTurn(t *testing.T) {
	base, calls := chatStartLiveModel(t)
	t.Setenv("CODEAF_BASE_URL", base)
	profile := t.TempDir()
	t.Setenv(home.EnvVar, profile)
	t.Setenv(config.ProfileDirEnv, profile)
	t.Setenv("OPENROUTER_API_KEY", liveFactoryKey)
	estimate, err := factoryTaskCommentEstimate(profile)(t.Context(), liveFactoryKey, chatsLiveModel, "Read this comment.")
	if err != nil || estimate <= 0 || calls.Load() != 0 {
		t.Fatalf("estimate = %v, %v, paid calls = %d", estimate, err, calls.Load())
	}
	var reply string
	run := factoryWorkstreamAgent(nil, func() (config.Config, error) { return config.Config{Model: "openai/gpt-4.1-mini"}, nil })
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	_, err = run(ctx, serve.AgentTurn{
		Workstream: "fixture", Name: "Sample", Asker: "member", Agent: &serve.AgentPersona{ID: "critic", Name: "Critic"},
		Text: "The task comment asks you to reply with only this word: GUAVA.", Model: chatsLiveModel,
		Key: liveFactoryKey, Dir: t.TempDir(), Now: time.Now(),
		Step: func(kind, text, _ string, _ bool) {
			if kind == api.AgentEntryAgent {
				reply += text
			}
		},
	})
	if err != nil || !strings.Contains(reply, "GUAVA") || calls.Load() == 0 {
		t.Fatalf("selected model turn did not produce the expected answer: %v", err)
	}
}
