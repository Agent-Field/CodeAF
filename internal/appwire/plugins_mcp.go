package appwire

import (
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/connect"
)

// MCPServers is the profile's saved MCP connection settings.
type MCPServers struct {
	Servers     []config.MCPServer        `json:"servers"`
	Connections []connect.CustomMCPServer `json:"connections,omitempty"`
}

// MCPServerUpdate replaces one saved revision's choices.
type MCPServerUpdate struct {
	ID  string `json:"id"`
	Rev int    `json:"rev"`
	config.MCPServerSpec
}

type savedMCPServers interface {
	SavedMCPServers() ([]config.MCPServer, error)
	SaveMCPServer(string, int, config.MCPServerSpec) (config.MCPServer, error)
}

func mcpSettings[P, R any](name string, call func(savedMCPServers, P) (R, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		s, ok := e.(savedMCPServers)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		out, err := call(s, p)
		return &out, err
	})
}

func init() {
	methods["plugins.mcp_list"] = mcpSettings("plugins.mcp_list", func(e savedMCPServers, _ struct{}) (MCPServers, error) {
		rows, err := e.SavedMCPServers()
		out := MCPServers{Servers: nonNil(rows)}
		if live, ok := e.(interface {
			CustomMCPConnectionList() ([]connect.CustomMCPServer, error)
		}); ok && err == nil {
			out.Connections, err = live.CustomMCPConnectionList()
		}
		return out, err
	})
	methods["plugins.mcp_add"] = mcpSettings("plugins.mcp_add", func(e savedMCPServers, p config.MCPServerSpec) (config.MCPServer, error) {
		return e.SaveMCPServer("", 0, p)
	})
	methods["plugins.mcp_update"] = mcpSettings("plugins.mcp_update", func(e savedMCPServers, p MCPServerUpdate) (config.MCPServer, error) {
		if p.ID == "" || p.Rev < 1 {
			return config.MCPServer{}, Errorf(CodeBadParams, "id and rev are required")
		}
		return e.SaveMCPServer(p.ID, p.Rev, p.MCPServerSpec)
	})
}
