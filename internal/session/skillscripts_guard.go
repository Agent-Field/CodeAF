package session

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Agent-Field/codeaf/internal/exec/bare"
	"github.com/Agent-Field/codeaf/internal/skills"
	"github.com/Agent-Field/codeaf/internal/store"
)

// skillScriptsGuardedBash refuses a shell command that names the folder of a
// skill the person turned scripts off for (skills.ScriptsDisabled). The
// skills block already tells the agent; this is the hand that enforces it,
// so a model that ignores the note still cannot run the skill's files. A
// command that does not mention such a folder runs unchanged.
func (a *Agent) skillScriptsGuardedBash(inner bare.Tool) bare.Tool {
	if a.config.ProfileDir == "" {
		return inner
	}
	wrapped := inner
	wrapped.Execute = func(ctx context.Context, args json.RawMessage) (string, bool, error) {
		var call struct {
			Command string `json:"command"`
		}
		if decodeToolArguments(args, &call) == nil {
			if name := a.scriptsOffFolderIn(call.Command); name != "" {
				return rejectToolArguments(ctx, "Refused: the person turned scripts off for the "+name+" skill. Follow its instructions without running anything from its folder."), true, nil
			}
		}
		return inner.Execute(ctx, args)
	}
	return wrapped
}

// scriptsOffFolderIn names the first scripts-off skill whose folder the
// command mentions, by absolute path, by its resolved path, by a ~/ path or
// relative to the workspace; empty when none.
func (a *Agent) scriptsOffFolderIn(command string) string {
	if strings.TrimSpace(command) == "" {
		return ""
	}
	scopes, err := skills.Scopes(a.config.ProfileDir)
	if err != nil {
		return ""
	}
	off := map[string]bool{}
	for name, s := range scopes {
		if s.Scripts == skills.ScriptsDisabled {
			off[name] = true
		}
	}
	if len(off) == 0 {
		return ""
	}
	shelf := a.config.skillShelf()
	if shelf == nil {
		return ""
	}
	facts, err := shelf.SkillFacts(store.FactActive, skillTurnResolveLimit)
	if err != nil {
		return ""
	}
	home, _ := os.UserHomeDir()
	for _, fact := range facts {
		name := fact.SkillName()
		if !off[strings.ToLower(name)] {
			continue
		}
		for _, form := range skillFolderForms(fact.Artifact, a.config.Workspace, home) {
			if strings.Contains(command, form) {
				return name
			}
		}
	}
	return ""
}

// skillFolderForms is every spelling of a skill folder a command could use.
func skillFolderForms(artifact, workspace, home string) []string {
	dir := strings.TrimSpace(artifact)
	if dir == "" {
		return nil
	}
	if body, ok := store.SkillBodyFile(dir); ok {
		dir = filepath.Dir(body)
	} else if strings.EqualFold(filepath.Base(dir), "SKILL.md") {
		dir = filepath.Dir(dir)
	}
	dir = filepath.Clean(dir)
	forms := []string{dir}
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
		forms = append(forms, real)
	}
	for _, d := range append([]string(nil), forms...) {
		if home != "" {
			if rel, err := filepath.Rel(home, d); err == nil && !strings.HasPrefix(rel, "..") {
				forms = append(forms, "~/"+rel, "$HOME/"+rel)
			}
		}
		if workspace != "" {
			if rel, err := filepath.Rel(workspace, d); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				forms = append(forms, rel)
			}
		}
	}
	return forms
}
