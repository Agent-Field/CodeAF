package session

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/skills"
)

// applySkillDefaultsLocked puts the person's new-chat skill defaults
// (skills.NewChatDefaults) in front of a NEW conversation, once, before its
// first message. A conversation that already holds a person's message is not
// new: it keeps exactly the skills it has. A default is an attachment like any
// other, so the person can take it off for this chat. Called with a.mu held.
func (a *Agent) applySkillDefaultsLocked() {
	if a.skillDefaultsSeen {
		return
	}
	a.skillDefaultsSeen = true
	if a.config.ProfileDir == "" {
		return
	}
	for _, m := range a.messages {
		if m.Role == "user" {
			return
		}
	}
	for _, name := range skills.NewChatDefaults(a.config.ProfileDir) {
		if !containsSkillName(a.attachedSkills, name) {
			a.attachedSkills = append(a.attachedSkills, name)
		}
	}
}

// scriptsOffNote tells the agent which carried skills the person keeps from
// running scripts (skills.ScriptsDisabled); empty when none.
func (a *Agent) scriptsOffNote(carried []string) string {
	if a.config.ProfileDir == "" {
		return ""
	}
	off := []string{}
	for _, name := range carried {
		if skills.ScriptsOff(a.config.ProfileDir, name) {
			off = append(off, name)
		}
	}
	if len(off) == 0 {
		return ""
	}
	return "\n\nThe person turned scripts off for " + strings.Join(off, ", ") + ": follow the instructions, but do not run any script or program from those skills' folders."
}
