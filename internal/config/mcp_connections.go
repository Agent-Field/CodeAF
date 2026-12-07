package config

import "encoding/json"

// ReadMCPServer reads the saved, non-secret settings for one server.
func ReadMCPServer(profile, id string) (MCPServer, error) {
	rows, err := SavedMCPServers(profile)
	if err != nil {
		return MCPServer{}, err
	}
	for _, row := range rows {
		if row.ID == id {
			return row, nil
		}
	}
	return MCPServer{}, ErrMCPServerMissing
}

// WithSavedMCPServer serializes a credential write against saved-setting edits.
// commit must only write to the credential store.
func WithSavedMCPServer(profile, id string, rev int, commit func() error) error {
	return editProfile(profile, mcpServersKey, func(held map[string]json.RawMessage) (profileChange, error) {
		rows, err := mcpServersIn(held)
		if err != nil {
			return profileChange{}, err
		}
		for _, row := range rows {
			if row.ID != id {
				continue
			}
			if row.Rev != rev {
				return profileChange{}, ErrMCPServerStale
			}
			return profileChange{}, commit()
		}
		return profileChange{}, ErrMCPServerMissing
	})
}

// RemoveMCPServer removes saved settings and clears credentials while holding
// the same lock as connection changes. A failed settings write leaves the
// server disconnected and can be retried.
func RemoveMCPServer(profile, id string, rev int, clear func() error) error {
	return editProfile(profile, mcpServersKey, func(held map[string]json.RawMessage) (profileChange, error) {
		rows, err := mcpServersIn(held)
		if err != nil {
			return profileChange{}, err
		}
		for i, row := range rows {
			if row.ID != id {
				continue
			}
			if row.Rev != rev {
				return profileChange{}, ErrMCPServerStale
			}
			if err := clear(); err != nil {
				return profileChange{}, err
			}
			return encodeChange(map[string]any{mcpServersKey: append(rows[:i], rows[i+1:]...)})
		}
		return profileChange{}, ErrMCPServerMissing
	})
}
