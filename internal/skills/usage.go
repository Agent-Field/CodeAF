package skills

import (
	"bufio"
	"encoding/json"
	"errors"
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

// RecentUse is one turn that carried a skill.
type RecentUse struct {
	Chat string    `json:"chat"`
	At   time.Time `json:"at"`
}

// Uses is one skill's count and its most recent uses, newest first.
type Uses struct {
	Count  int         `json:"count"`
	Recent []RecentUse `json:"recent"`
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
	if profile == "" || len(names) == 0 || chat == "" {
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
		u.Recent = append([]RecentUse{{Chat: chat, At: at.UTC()}}, u.Recent...)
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

// UsesFile is the profile file that keeps which skills each chat turn carried
// (L08 "Used", L09 Uses and Recent uses). One JSON line per turn, appended.
const UsesFile = "skill-uses.jsonl"

// usesMost is how many of the newest turns ReadUses returns.
const usesMost = 4096

// Use is one chat turn that carried skills.
type Use struct {
	At     time.Time `json:"at"`
	Chat   string    `json:"chat,omitempty"`
	Skills []string  `json:"skills"`
}

// RecordUse appends one turn's skills to the profile's log. A turn with no
// skills, or no profile, records nothing.
func RecordUse(profileDir, chat string, names []string, at time.Time) error {
	if profileDir == "" || len(names) == 0 {
		return nil
	}
	line, err := json.Marshal(Use{At: at.UTC(), Chat: chat, Skills: names})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(profileDir, UsesFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

// ReadUses is the profile's newest recorded turns, oldest first. A missing
// log is no uses; a line that does not parse is skipped.
func ReadUses(profileDir string) ([]Use, error) {
	f, err := os.Open(filepath.Join(profileDir, UsesFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Use
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		var u Use
		if json.Unmarshal(scan.Bytes(), &u) == nil && len(u.Skills) > 0 {
			out = append(out, u)
		}
	}
	if len(out) > usesMost {
		out = out[len(out)-usesMost:]
	}
	return out, scan.Err()
}

// UseCount is how often name was used: in all, and since since.
func UseCount(uses []Use, name string, since time.Time) (all, recent int, last time.Time) {
	for _, u := range uses {
		for _, n := range u.Skills {
			if strings.EqualFold(n, name) {
				all++
				if !u.At.Before(since) {
					recent++
				}
				if u.At.After(last) {
					last = u.At
				}
				break
			}
		}
	}
	return all, recent, last
}
