package session

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/teams"
)

const teamAddDescription = "Add an existing saved conversation to a team you manage. With no conversation, list available conversation ids and transcript paths; optionally filter by query. Copy a returned id or path into conversation. It retains its context, other memberships and reporting manager. Use team_start to create a new member instead."
const teamAddSchema = `{"type":"object","properties":{"conversation":{"type":"string","description":"An existing conversation id or transcript path from the listing."},"query":{"type":"string","description":"Filter the listing by title or workspace."},` + teamArgSchema + `},"additionalProperties":false}`

// teamAddKeptDescription and teamAddKeptSchema are team_add for a manager
// kept off this computer ([Agent.teamAddKept]): ids and titles, no paths.
const teamAddKeptDescription = "Add an existing saved conversation that is kept off this computer to a team you manage. With no conversation, list those conversations' ids and titles; optionally filter by title. Copy a returned id into conversation. It retains its context, other memberships and reporting manager. A conversation that can use this computer joins only when the person adds it in the app. Use team_start to create a new member instead."
const teamAddKeptSchema = `{"type":"object","properties":{"conversation":{"type":"string","description":"A conversation id from the listing."},"query":{"type":"string","description":"Filter the listing by title."},` + teamArgSchema + `},"additionalProperties":false}`
const teamRemoveDescription = "Remove a member from a team you manage. Its conversation, running work and memberships in other teams survive. Removing its reporting membership leaves it independent; other managers gain no authority. A manager cannot remove itself; appoint a replacement through Teams first."
const teamRemoveSchema = `{"type":"object","properties":{"handle":{"type":"string","description":"The member's alias in this team."},` + teamArgSchema + `},"required":["handle"],"additionalProperties":false}`

func (a *Agent) teamAddTool(ctx context.Context, args json.RawMessage) (string, bool, error) {
	var p struct{ Conversation, Query, Team string }
	if err := decodeToolArguments(args, &p); err != nil {
		return rejectToolArguments(ctx, invalidArgumentsPrefix+err.Error()), true, nil
	}
	t, role, refusal := a.teamTarget(p.Team, true)
	if refusal != "" {
		return refusal, true, nil
	}
	if t.Root {
		return "All teams holds team managers; add conversations to a regular team.", true, nil
	}
	query := strings.ToLower(strings.TrimSpace(p.Query))
	kept := a.config.keptOffComputer()
	var choices []SessionRow
	for _, project := range ReadWorld(PlacesRoot()).Projects {
		for _, row := range project.Sessions {
			words := row.Title
			if !kept {
				words += " " + row.Workspace + " " + row.ProjectDir
			}
			if !row.Archived && strings.Contains(strings.ToLower(words), query) {
				choices = append(choices, row)
			}
		}
	}
	if kept {
		return a.teamAddKept(p.Conversation, t, role, choices)
	}
	if p.Conversation == "" {
		var b strings.Builder
		b.WriteString("Existing conversations (copy an id or transcript path into conversation):\n")
		for _, row := range choices[:min(len(choices), teamReadMax)] {
			fmt.Fprintf(&b, "- %s · %s · %s\n", filepath.Base(filepath.Dir(row.Transcript)), row.Title, row.Transcript)
		}
		if len(choices) == 0 {
			b.WriteString("No matching saved conversations. Try another query or use team_start for a new member.")
		}
		return b.String(), false, nil
	}
	var found []SessionRow
	for _, row := range choices {
		if row.Transcript == p.Conversation || filepath.Base(filepath.Dir(row.Transcript)) == p.Conversation {
			found = append(found, row)
		}
	}
	if len(found) != 1 {
		return "That conversation is not uniquely present in the saved-conversation listing. Call team_add without conversation and copy its id or transcript path.", true, nil
	}
	return a.teamAddRow(t, role, found[0])
}

// savedMember is a saved conversation as a team would hold it: keyed by its
// journal's real path.
func savedMember(row SessionRow) teams.Member {
	key := filepath.Clean(row.Transcript)
	if real, err := filepath.EvalSymlinks(key); err == nil {
		key = real
	}
	where := row.ProjectDir
	if where == "" {
		where = row.Workspace
	}
	return teams.Member{Key: key, File: row.Transcript, Where: where, Word: row.Title}
}

// teamAddRow adds the saved conversation row to team t, which role manages.
func (a *Agent) teamAddRow(t teams.Team, role teamRole, row SessionRow) (string, bool, error) {
	member := savedMember(row)
	member.JoinedAt = time.Now()
	err := teams.UpdateOpen(a.config.teamProfile(), func(f *teams.File) error {
		current, ok := f.Team(t.ID)
		if !ok || current.Closed() || current.Manager != role.key {
			return fmt.Errorf("this conversation no longer manages the selected team")
		}
		return f.AddMember(t.ID, member)
	})
	if err != nil {
		return "The membership could not be added: " + err.Error(), true, nil
	}
	return fmt.Sprintf("Added %q to %q. Its conversation and other memberships are preserved; its reporting manager was not reassigned.", row.Title, t.Name), false, nil
}

// ── A MANAGER KEPT OFF THIS COMPUTER ADDS ONLY WHAT IS KEPT OFF IT ─────────
//
// A conversation kept off this computer (either mark) that runs a crew could
// list every saved conversation with its journal's path, and add one the
// person started, which can use this computer, to drive it with its whole
// belt (review of 2026-12-21). Its words to such a member already wait for
// the person (team_reach.go), but the person never chose to put it there.
//
// So its listing names each conversation by id and title and never by a path,
// its query reads titles alone (a folder is a path too), and it lists and
// adds only conversations kept off this computer: each is read through
// [Config.ReachesComputer], and one that cannot be read can use it. A
// conversation that can use this computer joins such a crew only when the
// person adds it in the app, and every message to it then waits for their
// approval. Between refusing such an add and asking the person about it,
// this refuses: the gate already asks the person for every team_add, so
// asking again would be a second card for one add, and the person's own add
// in the app is the asking.

// teamAddKeptRefusal is what the model is told about a conversation it may
// not add.
const teamAddKeptRefusal = "Not added: you add only a saved conversation kept off this computer, by an id from your listing. " +
	"A conversation that can use this computer joins your crew only when the person adds it in the app, and each message to it then waits for their approval. " +
	"Use team_start for a new member, which carries your mark."

// teamAddKept is team_add for a manager kept off this computer: choices are
// the saved conversations its query matched.
func (a *Agent) teamAddKept(conversation string, t teams.Team, role teamRole, choices []SessionRow) (string, bool, error) {
	if conversation == "" {
		var b strings.Builder
		n := 0
		for _, row := range choices {
			if n == teamReadMax {
				break
			}
			if a.config.reachesComputer(savedMember(row)) {
				continue
			}
			if n == 0 {
				b.WriteString("Saved conversations kept off this computer (copy an id into conversation):\n")
			}
			fmt.Fprintf(&b, "- %s · %s\n", filepath.Base(filepath.Dir(row.Transcript)), row.Title)
			n++
		}
		if n == 0 {
			b.WriteString("No matching saved conversation is kept off this computer. ")
			b.WriteString("A conversation that can use this computer joins your crew only when the person adds it in the app. Use team_start for a new member.")
		}
		return b.String(), false, nil
	}
	var found []SessionRow
	for _, row := range choices {
		if filepath.Base(filepath.Dir(row.Transcript)) == conversation {
			found = append(found, row)
		}
	}
	if len(found) != 1 || a.config.reachesComputer(savedMember(found[0])) {
		return teamAddKeptRefusal, true, nil
	}
	return a.teamAddRow(t, role, found[0])
}

func (a *Agent) teamRemoveTool(ctx context.Context, args json.RawMessage) (string, bool, error) {
	var p struct{ Handle, Team string }
	if err := decodeToolArguments(args, &p); err != nil {
		return rejectToolArguments(ctx, invalidArgumentsPrefix+err.Error()), true, nil
	}
	t, role, refusal := a.teamTarget(p.Team, true)
	if refusal != "" {
		return refusal, true, nil
	}
	m, ok := teamMemberByHandle(t, p.Handle)
	if !ok {
		return "No member has that alias in the selected team.", true, nil
	}
	if m.Key == t.Manager || t.Root {
		return "Appoint a replacement manager through Teams before removing this manager.", true, nil
	}
	err := teams.UpdateOpen(a.config.teamProfile(), func(f *teams.File) error {
		current, ok := f.Team(t.ID)
		if !ok || current.Closed() || current.Manager != role.key {
			return fmt.Errorf("this conversation no longer manages the selected team")
		}
		return f.RemoveMember(t.ID, m.Key)
	})
	if err != nil {
		return "The membership could not be removed: " + err.Error(), true, nil
	}
	return fmt.Sprintf("Removed @%s from %q. Its conversation, current work and other memberships remain.", m.Handle, t.Name), false, nil
}
