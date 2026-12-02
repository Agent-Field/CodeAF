package skills

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ── WHEN EACH SKILL WAS CARRIED INTO A TURN ────────────────────────────────
//
// A use is a turn that carried the skill (the "skills carried" notice): the
// person attached it, named it, or the words retrieved it. The file keeps a
// count per skill and its most recent uses. It is this computer's record only.

// UsageFileName is the usage file in the profile.
const UsageFileName = "skill_use.json"

// RecentUsesKept is how many recent uses each skill keeps.
const RecentUsesKept = 20

// Use is one turn that carried a skill.
type Use struct {
	Chat string    `json:"chat"`
	At   time.Time `json:"at"`
}

// Uses is one skill's count and its most recent uses, newest first.
type Uses struct {
	Count  int   `json:"count"`
	Recent []Use `json:"recent"`
}

var usageMu sync.Mutex

func readUses(path string) map[string]Uses {
	rows := map[string]Uses{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &rows)
	}
	return rows
}

// NoteUses records that chat's turn at at carried names.
func NoteUses(profile string, names []string, chat string, at time.Time) error {
	if len(names) == 0 || chat == "" {
		return nil
	}
	path := filepath.Join(profile, UsageFileName)
	usageMu.Lock()
	defer usageMu.Unlock()
	rows := readUses(path)
	for _, name := range names {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			continue
		}
		u := rows[key]
		u.Count++
		u.Recent = append([]Use{{Chat: chat, At: at.UTC()}}, u.Recent...)
		if len(u.Recent) > RecentUsesKept {
			u.Recent = u.Recent[:RecentUsesKept]
		}
		rows[key] = u
	}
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

// UsesOf is name's record, nil when no turn has carried it.
func UsesOf(profile, name string) *Uses {
	usageMu.Lock()
	defer usageMu.Unlock()
	u, ok := readUses(filepath.Join(profile, UsageFileName))[strings.ToLower(strings.TrimSpace(name))]
	if !ok || u.Count == 0 {
		return nil
	}
	return &u
}
