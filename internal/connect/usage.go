package connect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// ── WHICH CHATS AND FOLDERS USED EACH CONNECTOR ────────────────────────────
//
// A conversation notes a connector each time one of its tools passes the
// standing check and is about to call it (session's serviceStanding). The
// file keeps, per connector, the chats and work folders that used it and when
// it was last used: facts this computer saw, never a guess. It holds this
// person's own use only; nothing here leaves the computer.

// UsageFileName is the usage file beside the connections store.
const UsageFileName = "connector_use.json"

const (
	usageChatsKept   = 1000
	usageFoldersKept = 50
)

// PluginUse is one connector's recorded use: how many chats used it, the work
// folders it was used from (most recent first, at most 50), and when last.
type PluginUse struct {
	Chats      int       `json:"chats"`
	Folders    []string  `json:"folders"`
	LastUsedAt time.Time `json:"last_used_at"`
}

type usageRow struct {
	Chats   []string  `json:"chats"`
	Folders []string  `json:"folders"`
	Last    time.Time `json:"last"`
}

var (
	usageMu    sync.Mutex
	usageCache = map[string]map[string]usageRow{}
)

func (m *Manager) usagePath() string {
	return filepath.Join(filepath.Dir(m.store.path), UsageFileName)
}

func readUsage(path string) map[string]usageRow {
	if rows, ok := usageCache[path]; ok {
		return rows
	}
	rows := map[string]usageRow{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &rows)
	}
	usageCache[path] = rows
	return rows
}

// NoteUse records that chat, working in folder, used service at at. A chat or
// folder already noted moves to the front; the file is rewritten atomically.
func (m *Manager) NoteUse(service, chat, folder string, at time.Time) error {
	if service == "" || chat == "" {
		return nil
	}
	path := m.usagePath()
	usageMu.Lock()
	defer usageMu.Unlock()
	rows := readUsage(path)
	row := rows[service]
	row.Chats = front(row.Chats, chat, usageChatsKept)
	if folder != "" {
		row.Folders = front(row.Folders, folder, usageFoldersKept)
	}
	row.Last = at.UTC()
	rows[service] = row
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Use is service's recorded use, nil when nothing used it here.
func (m *Manager) Use(service string) *PluginUse {
	usageMu.Lock()
	defer usageMu.Unlock()
	row, ok := readUsage(m.usagePath())[service]
	if !ok || len(row.Chats) == 0 {
		return nil
	}
	return &PluginUse{Chats: len(row.Chats), Folders: slices.Clone(row.Folders), LastUsedAt: row.Last}
}

// front is list with v first, deduplicated and cut to most.
func front(list []string, v string, most int) []string {
	out := append([]string{v}, slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == v })...)
	if len(out) > most {
		out = out[:most]
	}
	return out
}
