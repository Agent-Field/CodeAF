package appwire

import "github.com/Agent-Field/codeaf/internal/connect"

// FeatureMCPConnections advertises live custom MCP management.
const FeatureMCPConnections = "plugins.mcp_connections"

type MCPToolSet struct {
	ID       string `json:"id"`
	Revision string `json:"connection_rev"`
	Tool     string `json:"tool"`
	Enabled  *bool  `json:"enabled"`
}

type MCPRemove struct {
	ID  string `json:"id"`
	Rev int    `json:"rev"`
}

type MCPToolsResult struct {
	Tools []connect.CustomMCPTool `json:"tools"`
}

type mcpConnections interface {
	ConnectMCP(connect.CustomMCPConfig) (connect.CustomMCPServer, error)
	MCPTools(string) (MCPToolsResult, error)
	SetMCPTool(MCPToolSet) (connect.CustomMCPServer, error)
	RemoveMCP(MCPRemove) error
}

func mcpConnectionMethod[P, R any](call func(mcpConnections, P) (R, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		door, ok := e.(mcpConnections)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "custom MCP connections are unavailable")
		}
		out, err := call(door, p)
		return &out, err
	})
}

func init() {
	methods["plugins.mcp_connect"] = mcpConnectionMethod(func(e mcpConnections, p connect.CustomMCPConfig) (connect.CustomMCPServer, error) {
		if p.ID == "" || p.Rev < 1 {
			return connect.CustomMCPServer{}, Errorf(CodeBadParams, "id and rev are required")
		}
		return e.ConnectMCP(p)
	})
	methods["plugins.mcp_tools"] = mcpConnectionMethod(func(e mcpConnections, p PluginID) (MCPToolsResult, error) {
		if _, err := required("id", p.ID); err != nil {
			return MCPToolsResult{}, err
		}
		return e.MCPTools(p.ID)
	})
	methods["plugins.mcp_set_tool"] = mcpConnectionMethod(func(e mcpConnections, p MCPToolSet) (connect.CustomMCPServer, error) {
		if p.ID == "" || p.Revision == "" || p.Tool == "" || p.Enabled == nil {
			return connect.CustomMCPServer{}, Errorf(CodeBadParams, "id, connection_rev, tool and enabled are required")
		}
		return e.SetMCPTool(p)
	})
	methods["plugins.mcp_remove"] = mcpConnectionMethod(func(e mcpConnections, p MCPRemove) (Empty, error) {
		if p.ID == "" || p.Rev < 1 {
			return Empty{}, Errorf(CodeBadParams, "id and rev are required")
		}
		return Empty{}, e.RemoveMCP(p)
	})
}

// FeaturePluginsKeyReads advertises connect.Plugin.Reads: the named reads a
// connected key's connect-time probe proved (Stripe "invoices"), and the
// read-only tools those reads arm (stripe_list_invoices).
const FeaturePluginsKeyReads = "plugins.key_reads"
