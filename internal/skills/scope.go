package skills

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// A person's own rules for their skills, kept in their profile: whether a
// skill is put in front of every new chat, and what its scripts may do.
// A skill with neither rule set has no entry.

// Script postures. Ask is the default: running a skill's script is a shell
// command like any other, under the chat's approval posture. Disabled tells
// the agent never to run the skill's scripts.
const (
	ScriptsAsk      = "ask"
	ScriptsDisabled = "disabled"
)

// Scope is one skill's rules.
type Scope struct {
	NewChats bool   `json:"new_chats,omitempty"`
	Scripts  string `json:"scripts,omitempty"`
}

const scopeFile = "skill-scope.json"

// ScopesMost bounds how many skills carry rules.
const ScopesMost = 500

var scopeMu sync.Mutex

// ErrInvalidScope refuses an unknown posture or a bad name.
var ErrInvalidScope = errors.New("choose a skill and a script posture of ask or disabled")

// Scopes reads every skill's rules, by skill name in lower case.
func Scopes(profileDir string) (map[string]Scope, error) {
	out := map[string]Scope{}
	raw, err := os.ReadFile(filepath.Join(profileDir, scopeFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("invalid skill scope file")
	}
	return out, nil
}

// SetScope replaces one skill's rules and answers them as kept.
func SetScope(profileDir, name string, next Scope) (Scope, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if next.Scripts == "" {
		next.Scripts = ScriptsAsk
	}
	if name == "" || len(name) > 128 || !utf8Name(name) || (next.Scripts != ScriptsAsk && next.Scripts != ScriptsDisabled) {
		return Scope{}, ErrInvalidScope
	}
	scopeMu.Lock()
	defer scopeMu.Unlock()
	all, err := Scopes(profileDir)
	if err != nil {
		return Scope{}, err
	}
	if !next.NewChats && next.Scripts == ScriptsAsk {
		delete(all, name)
	} else {
		if _, kept := all[name]; !kept && len(all) >= ScopesMost {
			return Scope{}, errors.New("at most 500 skills can carry rules")
		}
		stored := next
		if stored.Scripts == ScriptsAsk {
			stored.Scripts = ""
		}
		all[name] = stored
	}
	raw, err := json.Marshal(all)
	if err != nil {
		return Scope{}, err
	}
	if err = os.MkdirAll(profileDir, 0o700); err != nil {
		return Scope{}, err
	}
	tmp := filepath.Join(profileDir, scopeFile+".tmp")
	if err = os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return Scope{}, err
	}
	if err = os.Rename(tmp, filepath.Join(profileDir, scopeFile)); err != nil {
		return Scope{}, err
	}
	return next, nil
}

// NewChatDefaults is the skills put in front of every new chat, sorted. A
// profile whose file cannot be read has none.
func NewChatDefaults(profileDir string) []string {
	all, err := Scopes(profileDir)
	if err != nil {
		return nil
	}
	out := []string{}
	for name, s := range all {
		if s.NewChats {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// ScriptsOff is whether the person told agents never to run name's scripts.
func ScriptsOff(profileDir, name string) bool {
	all, err := Scopes(profileDir)
	return err == nil && all[strings.ToLower(name)].Scripts == ScriptsDisabled
}

func utf8Name(name string) bool {
	return !strings.ContainsAny(name, "\n\r\t/\\")
}
