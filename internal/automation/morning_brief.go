package automation

import "strings"

// MorningBriefStarter is the exact existing Desk starter. Its full text and
// creation scope identify rows saved before Action.MorningBriefProject was recorded.
const MorningBriefStarter = "Write my morning brief from real changes in this project since the last brief. If nothing changed, say so in one line. Cover completed work and anything waiting for me. Leave the project unchanged."

// IsMorningBrief reports a Personal project order bound to recorded task facts.
// Keep the exact starter as a compatibility path for already ratified orders.
func (a Automation) IsMorningBrief() bool {
	if !a.morningBriefScope() {
		return false
	}
	if a.Action.MorningBriefProject != "" {
		return a.Action.MorningBriefProject == a.Workstream
	}
	return a.Title == "Morning brief" && strings.TrimSpace(a.Action.Do) == MorningBriefStarter
}

func (a Automation) morningBriefScope() bool {
	return strings.TrimSpace(a.Workstream) != "" && !a.OrgWorkstream() &&
		a.CreatedBy != nil && a.CreatedBy.ID == "you" && a.AnswersIn == ScopeNotHere &&
		a.Look == nil && !a.Worktree
}

// morningBriefBinding keeps the approved scope across whole-action edits and
// gives older approved starter rows the same protection.
func morningBriefBinding(current Automation) string {
	if current.Action.MorningBriefProject == "" && current.Status != StatusProposed && current.IsMorningBrief() {
		return current.Workstream
	}
	return current.Action.MorningBriefProject
}
