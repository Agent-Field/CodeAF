package main

import (
	"context"
	"errors"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/connect"
)

const appMCPWait = 30 * time.Second

func mcpConnectionError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, connect.ErrCustomMCPConfig):
		return appwire.Errorf(appwire.CodeBadParams, "%s", err)
	case errors.Is(err, connect.ErrCustomMCPConflict), errors.Is(err, config.ErrMCPServerStale):
		return appwire.Errorf(appwire.CodeConflict, "the MCP server changed; reload it")
	case errors.Is(err, connect.ErrCustomMCPNotFound), errors.Is(err, config.ErrMCPServerMissing):
		return appwire.Errorf(appwire.CodeNotFound, "%s", err)
	case errors.Is(err, connect.ErrCustomMCPOff):
		return appwire.Errorf(appwire.CodeForbidden, "%s", err)
	default:
		return appwire.Errorf(appwire.CodeEngine, "the MCP connection operation did not complete")
	}
}

func (b *appBackend) ConnectMCP(p connect.CustomMCPConfig) (connect.CustomMCPServer, error) {
	m, err := b.pluginManager()
	if err != nil {
		return connect.CustomMCPServer{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), appMCPWait)
	defer cancel()
	out, err := m.SaveCustomMCP(ctx, p)
	if err == nil {
		b.emit.Emit(appwire.EventPluginsChanged, appwire.PluginsChanged{ID: p.ID})
	}
	return out, mcpConnectionError(err)
}
func (b *appBackend) MCPTools(id string) (appwire.MCPToolsResult, error) {
	m, err := b.pluginManager()
	if err != nil {
		return appwire.MCPToolsResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), appMCPWait)
	defer cancel()
	tools, err := m.CustomMCPTools(ctx, id)
	return appwire.MCPToolsResult{Tools: tools}, mcpConnectionError(err)
}
func (b *appBackend) SetMCPTool(p appwire.MCPToolSet) (connect.CustomMCPServer, error) {
	m, err := b.pluginManager()
	if err != nil {
		return connect.CustomMCPServer{}, err
	}
	if p.Enabled == nil {
		return connect.CustomMCPServer{}, appwire.Errorf(appwire.CodeBadParams, "enabled is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), appMCPWait)
	defer cancel()
	out, err := m.SetCustomMCPTool(ctx, p.ID, p.Revision, p.Tool, *p.Enabled)
	if err == nil {
		b.emit.Emit(appwire.EventPluginsChanged, appwire.PluginsChanged{ID: p.ID})
	}
	return out, mcpConnectionError(err)
}
func (b *appBackend) RemoveMCP(p appwire.MCPRemove) error {
	m, err := b.pluginManager()
	if err != nil {
		return err
	}
	err = m.RemoveCustomMCP(p.ID, p.Rev)
	if err == nil {
		b.emit.Emit(appwire.EventPluginsChanged, appwire.PluginsChanged{ID: p.ID})
	}
	return mcpConnectionError(err)
}

func (b *appBackend) CustomMCPConnectionList() ([]connect.CustomMCPServer, error) {
	m, err := b.pluginManager()
	if err != nil {
		return nil, err
	}
	out, err := m.CustomMCPServers()
	return out, mcpConnectionError(err)
}
