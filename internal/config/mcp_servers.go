package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"unicode"
)

const mcpServersKey = "tools.mcp_servers"

var (
	ErrMCPServerInvalid = errors.New("invalid MCP server")
	ErrMCPServerStale   = errors.New("the MCP server has changed; read it again")
	ErrMCPServerMissing = errors.New("MCP server not found")
)

// MCPServerSpec is the person's saved endpoint and per-server access choice.
type MCPServerSpec struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	Transport string `json:"transport,omitempty" enum:"stdio"`
	Access    string `json:"access" enum:"yes,ask,off,inherit"`
}

// MCPServer is one saved server configuration, independent of any sign-in.
type MCPServer struct {
	ID  string `json:"id"`
	Rev int    `json:"rev"`
	MCPServerSpec
}

// SavedMCPServers returns the profile's server configurations in saved order.
func SavedMCPServers(profile string) ([]MCPServer, error) {
	held, err := readProfileConfigStrict(profile)
	if err != nil {
		return nil, err
	}
	return mcpServersIn(held)
}

func mcpServersIn(held map[string]json.RawMessage) ([]MCPServer, error) {
	rows := []MCPServer{}
	if raw := held[mcpServersKey]; len(raw) != 0 {
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// SaveMCPServer adds a server when id is empty or replaces the specified
// revision. All choices are explicit when the endpoint changes.
func SaveMCPServer(profile, id string, rev int, spec MCPServerSpec) (MCPServer, error) {
	spec.Name, spec.Address = strings.TrimSpace(spec.Name), strings.TrimSpace(spec.Address)
	if spec.Name == "" || len(spec.Name) > 120 || strings.ContainsFunc(spec.Name, unicode.IsControl) {
		return MCPServer{}, fmt.Errorf("%w: name must be one line of up to 120 bytes", ErrMCPServerInvalid)
	}
	if spec.Transport == "stdio" && spec.Address != "" {
		return MCPServer{}, fmt.Errorf("%w: stdio uses a command, not an address", ErrMCPServerInvalid)
	}
	if spec.Transport != "stdio" && (spec.Transport != "" || !validMCPAddress(spec.Address)) {
		return MCPServer{}, fmt.Errorf("%w: use an HTTPS endpoint or loopback HTTP, with no credentials, query or fragment", ErrMCPServerInvalid)
	}
	switch spec.Access {
	case "yes", "ask", "off", "inherit":
	default:
		return MCPServer{}, fmt.Errorf("%w: access must be yes, ask, off or inherit", ErrMCPServerInvalid)
	}

	saved := MCPServer{ID: id, Rev: rev + 1, MCPServerSpec: spec}
	err := editProfile(profile, mcpServersKey, func(held map[string]json.RawMessage) (profileChange, error) {
		rows, err := mcpServersIn(held)
		if err != nil {
			return profileChange{}, err
		}
		if id == "" {
			saved.ID, saved.Rev = "mcp_"+rand.Text(), 1
			return encodeChange(map[string]any{mcpServersKey: append(rows, saved)})
		}
		for i, row := range rows {
			if row.ID == id {
				if row.Rev != rev {
					return profileChange{}, ErrMCPServerStale
				}
				rows[i] = saved
				return encodeChange(map[string]any{mcpServersKey: rows})
			}
		}
		return profileChange{}, ErrMCPServerMissing
	})
	return saved, err
}

func validMCPAddress(address string) bool {
	u, err := url.Parse(address)
	if err != nil || len(address) > 2048 || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || strings.Contains(address, "#") ||
		strings.ContainsFunc(address, unicode.IsControl) {
		return false
	}
	host := u.Hostname()
	return u.Scheme == "https" || u.Scheme == "http" && (strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback())
}
