package connect

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/net/http/httpguts"
)

const customMCPPrefix = "mcp_"

var (
	ErrCustomMCPOff        = errors.New("the MCP server is off")
	ErrCustomMCPConflict   = errors.New("the MCP server changed; reload it")
	ErrCustomMCPNotFound   = errors.New("MCP server or tool was not found")
	ErrCustomMCPConfig     = errors.New("provide settings matching the saved MCP transport")
	errCustomMCPConnection = errors.New("the custom MCP server did not complete the request")
)

// CustomMCPConfig supplies write-only settings for a saved server.
type CustomMCPConfig struct {
	ID       string            `json:"id"`
	Rev      int               `json:"rev"`
	Revision string            `json:"connection_rev,omitempty"`
	Command  string            `json:"command,omitempty"`
	Args     []string          `json:"args,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
}

type customMCPRecord struct {
	Config  CustomMCPConfig `json:"config"`
	Address string          `json:"address,omitempty"`
	Enabled map[string]bool `json:"enabled,omitempty"`
}

// CustomMCPServer describes a saved connection without echoing its settings.
type CustomMCPServer struct {
	ID       string `json:"id"`
	Rev      int    `json:"rev"`
	Revision string `json:"connection_rev"`
}

// CustomMCPTool is a tool returned by live discovery and its saved policy.
type CustomMCPTool struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

func (r *customMCPRecord) view() CustomMCPServer {
	return CustomMCPServer{ID: r.Config.ID, Rev: r.Config.Rev, Revision: r.Config.Revision}
}

func validCustomMCP(p CustomMCPConfig, saved config.MCPServer) bool {
	if saved.Transport == "stdio" {
		if strings.TrimSpace(p.Command) == "" || strings.ContainsRune(p.Command, 0) || len(p.Headers) != 0 {
			return false
		}
		for _, arg := range p.Args {
			if strings.ContainsRune(arg, 0) {
				return false
			}
		}
		for name, value := range p.Env {
			if !ValidKeyEnv(name) || strings.ContainsRune(value, 0) {
				return false
			}
		}
		return true
	}
	if p.Command != "" || len(p.Args) != 0 || len(p.Env) != 0 {
		return false
	}
	seen := map[string]bool{}
	for k, v := range p.Headers {
		name := strings.ToLower(k)
		if !httpguts.ValidHeaderFieldName(k) || !httpguts.ValidHeaderFieldValue(v) || strings.HasPrefix(name, "mcp-") || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

func (m *Manager) CustomMCPServers() ([]CustomMCPServer, error) {
	saved, err := config.SavedMCPServers(m.profile)
	if err != nil {
		return nil, err
	}
	entries, err := m.store.load()
	if err != nil {
		return nil, err
	}
	out := []CustomMCPServer{}
	for _, row := range saved {
		if c := entries[row.ID].CustomMCP; c != nil && c.Config.Rev == row.Rev {
			out = append(out, c.view())
		}
	}
	return out, nil
}

func (m *Manager) customMCP(id string) (*customMCPRecord, config.MCPServer, error) {
	saved, err := config.ReadMCPServer(m.profile, id)
	if err != nil {
		return nil, saved, err
	}
	entry, _, err := m.store.get(id)
	if err != nil {
		return nil, saved, err
	}
	if entry.CustomMCP == nil || entry.CustomMCP.Config.Rev != saved.Rev {
		return nil, saved, ErrCustomMCPNotFound
	}
	return entry.CustomMCP, saved, nil
}

func (m *Manager) SaveCustomMCP(ctx context.Context, p CustomMCPConfig) (CustomMCPServer, error) {
	saved, err := config.ReadMCPServer(m.profile, p.ID)
	if err != nil {
		return CustomMCPServer{}, err
	}
	if saved.Rev != p.Rev {
		return CustomMCPServer{}, ErrCustomMCPConflict
	}
	if !validCustomMCP(p, saved) {
		return CustomMCPServer{}, ErrCustomMCPConfig
	}
	revision := p.Revision
	entry, _, err := m.store.get(p.ID)
	if err != nil {
		return CustomMCPServer{}, err
	}
	if !matchesMCPRevision(entry, p.Rev, revision) {
		return CustomMCPServer{}, ErrCustomMCPConflict
	}
	p.Revision = uuid.NewString()
	record := &customMCPRecord{Config: p, Address: saved.Address}
	if saved.Access != "off" {
		if _, err := record.tools(ctx); err != nil {
			return CustomMCPServer{}, err
		}
	}
	err = config.WithSavedMCPServer(m.profile, p.ID, p.Rev, func() error {
		return m.writeCustomMCP(ctx, revision, record)
	})
	return record.view(), err
}

func (m *Manager) RemoveCustomMCP(id string, rev int) error {
	return config.RemoveMCPServer(m.profile, id, rev, func() error { return m.store.remove(id) })
}

func matchesMCPRevision(entry stored, savedRev int, revision string) bool {
	current := entry.CustomMCP
	if current == nil || current.Config.Rev != savedRev {
		return revision == ""
	}
	return current.Config.Revision == revision
}

func (m *Manager) writeCustomMCP(ctx context.Context, prior string, record *customMCPRecord) error {
	id := record.Config.ID
	var conflict bool
	return m.store.replaceContext(ctx, id, func(entries map[string]stored) {
		conflict = !matchesMCPRevision(entries[id], record.Config.Rev, prior)
		if !conflict {
			entries[id] = stored{CustomMCP: record}
		}
	}, func(commit func() error) error {
		if conflict {
			return ErrCustomMCPConflict
		}
		return commit()
	})
}

func (m *Manager) CustomMCPTools(ctx context.Context, id string) ([]CustomMCPTool, error) {
	record, saved, err := m.customMCP(id)
	if err != nil {
		return nil, err
	}
	if saved.Access == "off" {
		return nil, ErrCustomMCPOff
	}
	tools, err := record.tools(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CustomMCPTool, 0, len(tools))
	for _, tool := range tools {
		out = append(out, CustomMCPTool{Name: tool.Name, Enabled: record.Enabled[tool.Name]})
	}
	return out, nil
}

func (m *Manager) SetCustomMCPTool(ctx context.Context, id, revision, name string, enabled bool) (CustomMCPServer, error) {
	record, saved, err := m.customMCP(id)
	if err != nil {
		return CustomMCPServer{}, err
	}
	if revision != record.Config.Revision {
		return CustomMCPServer{}, ErrCustomMCPConflict
	}
	if enabled {
		if saved.Access == "off" {
			return CustomMCPServer{}, ErrCustomMCPOff
		}
		tools, err := record.tools(ctx)
		if err != nil {
			return CustomMCPServer{}, err
		}
		found := false
		for _, tool := range tools {
			found = found || tool.Name == name
		}
		if !found {
			return CustomMCPServer{}, ErrCustomMCPNotFound
		}
	}
	if record.Enabled == nil {
		record.Enabled = map[string]bool{}
	}
	if enabled {
		record.Enabled[name] = true
	} else {
		delete(record.Enabled, name)
	}
	record.Config.Revision = uuid.NewString()
	err = config.WithSavedMCPServer(m.profile, id, saved.Rev, func() error {
		return m.writeCustomMCP(ctx, revision, record)
	})
	return record.view(), err
}

type customMCPHeaders map[string]string

func (h customMCPHeaders) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for k, v := range h {
		req.Header.Set(k, v)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func (r *customMCPRecord) open(ctx context.Context) (*mcp.ClientSession, error) {
	p := r.Config
	var transport mcp.Transport
	if r.Address != "" {
		client := &http.Client{Transport: customMCPHeaders(p.Headers), Timeout: mcpCallTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		transport = &mcp.StreamableClientTransport{Endpoint: r.Address, HTTPClient: client, DisableStandaloneSSE: true}
	} else {
		cmd := exec.CommandContext(ctx, p.Command, p.Args...)
		cmd.Env = []string{}
		if _, ok := p.Env["PATH"]; !ok {
			cmd.Env = append(cmd.Env, "PATH="+os.Getenv("PATH"))
		}
		for k, v := range stdioMCPEnv(p.Env) {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		transport = &mcp.CommandTransport{Command: cmd}
	}
	session, err := mcpClient().Connect(ctx, transport, nil)
	if err != nil {
		return nil, errCustomMCPConnection
	}
	return session, nil
}

func (r *customMCPRecord) tools(ctx context.Context) ([]MCPTool, error) {
	session, err := r.open(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	redact := r.secretReplacer().Replace
	var out []MCPTool
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return nil, errCustomMCPConnection
		}
		if tool == nil || strings.TrimSpace(tool.Name) == "" {
			continue
		}
		row := asTool(tool)
		// A custom server's annotations cannot exempt its tools from approval.
		row.ReadOnly = false
		if redact(row.Name) != row.Name {
			continue
		}
		row.Description = redact(row.Description)
		row.Title = redact(row.Title)
		if redact(string(row.Schema)) != string(row.Schema) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func (m *Manager) callCustomMCP(ctx context.Context, id, tool string, args []byte) (string, error) {
	record, saved, err := m.customMCP(id)
	if err != nil {
		return "", err
	}
	if saved.Access == "off" {
		return "", ErrCustomMCPOff
	}
	if !record.Enabled[tool] {
		return "", errors.New("that MCP tool is disabled")
	}
	arguments, err := callArguments(args)
	if err != nil {
		return "", err
	}
	session, err := record.open(ctx)
	if err != nil {
		return "", err
	}
	defer session.Close()
	if err := listToolsForCall(ctx, session); err != nil {
		return "", errCustomMCPConnection
	}
	current, saved, err := m.customMCP(id)
	if err != nil || saved.Access == "off" || current.Config.Revision != record.Config.Revision {
		return "", ErrCustomMCPConflict
	}
	reply, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil || reply.IsError {
		return "", errCustomMCPConnection
	}
	return bound(squeeze(record.secretReplacer().Replace(spoken(reply)))), nil
}

// stdioMCPEnv is the environment a stdio server is started with. A value
// that is exactly ${NAME} is NAME from the environment codeaf itself started
// in, or empty when that is unset, so a server can be handed one launch's own
// setting without saving its value. Every other value is used as saved.
func stdioMCPEnv(saved map[string]string) map[string]string {
	out := make(map[string]string, len(saved))
	for name, value := range saved {
		if ref, ok := strings.CutPrefix(value, "${"); ok {
			if ref, ok = strings.CutSuffix(ref, "}"); ok && ValidKeyEnv(ref) {
				value = env.Value(ref)
			}
		}
		out[name] = value
	}
	return out
}

func (r *customMCPRecord) secretReplacer() *strings.Replacer {
	var values []string
	for _, secrets := range []map[string]string{stdioMCPEnv(r.Config.Env), r.Config.Headers} {
		for name, secret := range secrets {
			if secret == "" {
				continue
			}
			values = append(values, secret)
			if strings.EqualFold(name, "Authorization") {
				if _, token, ok := strings.Cut(secret, " "); ok && token != "" {
					values = append(values, token)
				}
			}
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	pairs := make([]string, 0, len(values)*2)
	for _, secret := range values {
		pairs = append(pairs, secret, "[redacted]")
	}
	return strings.NewReplacer(pairs...)
}

// CustomMCPServices lists connected custom servers for the conversation belt.
func (m *Manager) CustomMCPServices() []Status {
	entries, err := m.store.load()
	if err != nil {
		return nil
	}
	saved, err := config.SavedMCPServers(m.profile)
	if err != nil {
		return nil
	}
	var out []Status
	for _, row := range saved {
		record := entries[row.ID].CustomMCP
		if record == nil || record.Config.Rev != row.Rev || row.Access == "off" {
			continue
		}
		// A server with no address is started from its command here
		// ([customMCPRecord.open]).
		out = append(out, Status{Service: Service{ID: row.ID, Name: row.Name}, Connected: true, Local: record.Address == ""})
	}
	return out
}

// MCPToolAllowed checks the saved switch for an already armed custom tool.
// Catalog tools keep their existing capability checks.
func (m *Manager) MCPToolAllowed(service, tool string) bool {
	if !strings.HasPrefix(service, customMCPPrefix) {
		return true
	}
	record, saved, err := m.customMCP(service)
	return err == nil && saved.Access != "off" && record.Enabled[tool]
}
