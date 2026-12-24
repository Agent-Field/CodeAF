package connect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCustomMCPKeepsSecretsAndEnforcesToolPolicy(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "hello"}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "hello"}}}, nil, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "test-secret" {
			w.WriteHeader(401)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer httpServer.Close()
	profile := t.TempDir()
	m, err := NewManager(profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := config.SaveMCPServer(profile, "", 0, config.MCPServerSpec{Name: "Test", Address: httpServer.URL, Access: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := m.SaveCustomMCP(t.Context(), CustomMCPConfig{ID: saved.ID, Rev: saved.Rev, Headers: map[string]string{"Authorization": "test-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	m, err = NewManager(profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := m.CustomMCPServers()
	wire, _ := json.Marshal(rows)
	if err != nil || len(rows) != 1 || strings.Contains(string(wire), "test-secret") {
		t.Fatalf("list: %s, %v", wire, err)
	}
	if _, err = m.MCPCall(t.Context(), info.ID, "hello", nil); err == nil {
		t.Fatal("disabled tool ran")
	}
	tools, err := m.CustomMCPTools(t.Context(), info.ID)
	if err != nil || len(tools) != 1 || tools[0].Enabled {
		t.Fatalf("tools: %+v, %v", tools, err)
	}
	info, err = m.SetCustomMCPTool(t.Context(), info.ID, info.Revision, "hello", true)
	if err != nil {
		t.Fatal(err)
	}
	m, err = NewManager(profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	if answer, err := m.MCPCall(t.Context(), info.ID, "hello", nil); err != nil || answer != "hello" {
		t.Fatalf("call: %s, %v", answer, err)
	}
	if err := m.RemoveCustomMCP(info.ID, saved.Rev); err != nil {
		t.Fatal(err)
	}
	if _, err := m.MCPCall(t.Context(), info.ID, "hello", nil); err == nil {
		t.Fatal("removed tool ran")
	}
}

func TestCustomMCPStdioUsesSavedArgsAndEnv(t *testing.T) {
	if os.Getenv("MCP_FIXTURE") != "" {
		if os.Args[len(os.Args)-1] != "fixture-arg" {
			os.Exit(1)
		}
		server := mcp.NewServer(&mcp.Implementation{Name: "stdio fixture", Version: "1"}, nil)
		mcp.AddTool(server, &mcp.Tool{Name: "stdio_tool"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "hello " + os.Getenv("MCP_FIXTURE")}}}, nil, nil
		})
		if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	profile := t.TempDir()
	m, err := NewManager(profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := config.SaveMCPServer(profile, "", 0, config.MCPServerSpec{Name: "Stdio", Transport: "stdio", Access: "inherit"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := m.SaveCustomMCP(ctx, CustomMCPConfig{ID: saved.ID, Rev: saved.Rev, Command: os.Args[0],
		Args: []string{"-test.run=^TestCustomMCPStdioUsesSavedArgsAndEnv$", "--", "fixture-arg"}, Env: map[string]string{"MCP_FIXTURE": "stdio-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.CapabilityState(saved.ID, CapabilityAct); got != "inherit" {
		t.Fatalf("custom server access = %q, want inherit", got)
	}
	enabled, err := m.SetCustomMCPTool(ctx, info.ID, info.Revision, "stdio_tool", true)
	if err != nil {
		t.Fatal(err)
	}
	result, err := m.MCPCall(ctx, info.ID, "stdio_tool", nil)
	if err != nil || result != "hello [redacted]" {
		t.Fatalf("call: %q, %v", result, err)
	}
	if _, err = m.SetCustomMCPTool(ctx, info.ID, info.Revision, "stdio_tool", false); !errors.Is(err, ErrCustomMCPConflict) {
		t.Fatalf("stale update: %v", err)
	}
	if _, err = m.SetCustomMCPTool(ctx, info.ID, enabled.Revision, "stdio_tool", false); err != nil {
		t.Fatal(err)
	}
	if _, err = m.MCPCall(ctx, info.ID, "stdio_tool", nil); err == nil {
		t.Fatal("disabled tool remained callable")
	}
}

func TestCustomMCPStdioEnvReadsReferencesFromTheLaunch(t *testing.T) {
	if os.Getenv("MCP_REF_FIXTURE") == "serve" {
		server := mcp.NewServer(&mcp.Implementation{Name: "ref fixture", Version: "1"}, nil)
		mcp.AddTool(server, &mcp.Tool{Name: "ref_tool"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			text := fmt.Sprintf("launch=%s matches=%t literal=%t unset=%q", os.Getenv("MCP_REF_LAUNCH"),
				os.Getenv("MCP_REF_LAUNCH") == "per-launch-value", os.Getenv("MCP_REF_LITERAL") == "a${MCP_REF_PARENT}", os.Getenv("MCP_REF_UNSET"))
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
		})
		if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	t.Setenv("MCP_REF_PARENT", "per-launch-value")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	profile := t.TempDir()
	m, err := NewManager(profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := config.SaveMCPServer(profile, "", 0, config.MCPServerSpec{Name: "Refs", Transport: "stdio", Access: "yes"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := m.SaveCustomMCP(ctx, CustomMCPConfig{ID: saved.ID, Rev: saved.Rev, Command: os.Args[0],
		Args: []string{"-test.run=^TestCustomMCPStdioEnvReadsReferencesFromTheLaunch$"},
		Env: map[string]string{
			"MCP_REF_FIXTURE": "serve",
			"MCP_REF_LAUNCH":  "${MCP_REF_PARENT}",
			"MCP_REF_LITERAL": "a${MCP_REF_PARENT}",
			"MCP_REF_UNSET":   "${MCP_REF_NOT_SET_ANYWHERE}",
		}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetCustomMCPTool(ctx, info.ID, info.Revision, "ref_tool", true); err != nil {
		t.Fatal(err)
	}
	result, err := m.MCPCall(ctx, info.ID, "ref_tool", nil)
	if err != nil {
		t.Fatal(err)
	}
	// The launch's value reaches the server and, like any saved value, is
	// redacted from what it returns. A value that only contains a reference
	// is passed as written, and an unset reference is empty.
	if want := `launch=[redacted] matches=true literal=true unset=""`; result != want {
		t.Fatalf("call = %q, want %q", result, want)
	}
}
