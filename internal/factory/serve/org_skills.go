package serve

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/skills"
)

func (h *Handler) orgSkillRoutes() {
	h.read("/v1/skills", h.listOrgSkills)
	h.read("/v1/skills/{id}", h.readOrgSkill)
	h.read("/v1/skills/{id}/usage", h.readOrgSkillUsage)
	h.route("/v1/skills/{id}/scope", map[string]http.HandlerFunc{http.MethodPut: h.setOrgSkillScope})
}

// The organization operator provisions this file in the organization store.
// Never discover a catalog from the server account's personal skill roots.
func (h *Handler) provisionedSkills() ([]api.OrgSkill, error) {
	file, err := os.Open(filepath.Join(h.config.Store.Root(), "org-skills.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const maxCatalogBytes = 2 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxCatalogBytes+1))
	if err != nil {
		return nil, err
	}
	var rows []api.OrgSkill
	invalid := errors.New("invalid provisioned organization skill catalog")
	if len(data) > maxCatalogBytes || json.Unmarshal(data, &rows) != nil {
		return nil, invalid
	}
	slices.SortFunc(rows, func(a, b api.OrgSkill) int { return cmp.Compare(a.ID, b.ID) })
	for i := range rows {
		row := &rows[i]
		if row.ID == "" || len(row.ID) > 128 || strings.TrimSpace(row.ID) != row.ID ||
			strings.ContainsAny(row.ID, "/\\?#%, \r\n\t") || row.ID == "." || row.ID == ".." ||
			row.Name == "" || row.Owner == "" || row.Version == "" || row.Revision < 1 ||
			(i > 0 && rows[i-1].ID == row.ID) {
			return nil, invalid
		}
		row.Source = "organization"
		row.Description = skills.Description(row.Body)
		// The manifest contains the bytes. A name never grants access to disk.
		row.Files = slices.AppendSeq([]string{}, maps.Keys(row.SupportingFiles))
		for _, name := range row.Files {
			if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || strings.ContainsFunc(name, unicode.IsControl) {
				return nil, invalid
			}
		}
		slices.Sort(row.Files)
	}
	return rows, nil
}

func (h *Handler) listOrgSkills(w http.ResponseWriter, r *http.Request) {
	v, ok := h.orgRoleCaller(w, r)
	if !ok {
		return
	}
	rows, err := h.orgSkillsWithScope()
	if h.failed(w, err) {
		return
	}
	// What each skill does, and how often the caller's own chats ran the
	// revision listed (L08 "What it does", "Used"). Only the caller's uses:
	// another member's chats are theirs.
	uses := map[string]int{}
	if v.Handle != "" {
		mine, err := h.config.Store.OrgSkillUsage(v.Handle)
		if h.failed(w, err) {
			return
		}
		for _, use := range mine {
			for id, rev := range use.Skills {
				uses[id+"@"+strconv.Itoa(rev)]++
			}
		}
	}
	for i := range rows {
		rows[i].Description = skills.Describe(rows[i].Body)
		rows[i].Uses = uses[rows[i].ID+"@"+strconv.Itoa(rows[i].Revision)]
	}
	cursor := r.URL.Query().Get("cursor")
	out := api.OrgSkillCatalog{Skills: []api.OrgSkillSummary{}, Total: len(rows)}
	const pageSize = 50
	for _, row := range rows {
		if row.ID <= cursor {
			continue
		}
		if len(out.Skills) == pageSize {
			out.NextCursor = out.Skills[pageSize-1].ID
			break
		}
		out.Skills = append(out.Skills, row.OrgSkillSummary)
	}
	h.write(w, http.StatusOK, out)
}

func (h *Handler) readOrgSkill(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.orgRoleCaller(w, r); !ok {
		return
	}
	revision, err := strconv.Atoi(r.URL.Query().Get("revision"))
	if err != nil || revision < 1 {
		h.fail(w, http.StatusUnprocessableEntity, "revision must name the skill revision you read")
		return
	}
	rows, err := h.orgSkillsWithScope()
	if h.failed(w, err) {
		return
	}
	for _, row := range rows {
		if row.ID != r.PathValue("id") {
			continue
		}
		if row.Revision != revision {
			h.fail(w, http.StatusConflict, "skill revision has changed")
			return
		}
		h.write(w, http.StatusOK, row)
		return
	}
	h.fail(w, http.StatusNotFound, "skill not found")
}

func (h *Handler) orgSkillsWithScope() ([]api.OrgSkill, error) {
	rows, err := h.provisionedSkills()
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	scopes, err := h.config.Store.OrgSkillScopes()
	if err != nil {
		return nil, err
	}
	agents, err := h.config.Store.OrgAgents()
	if err != nil {
		return nil, err
	}
	targets := []string{"new_chats"}
	roles := make(map[string]bool)
	for id, agent := range agents {
		if agent.Roster == factory.AgentRosterOrg {
			roles[id] = true
			targets = append(targets, id)
		}
	}
	slices.Sort(targets[1:])
	for i := range rows {
		row := &rows[i]
		scope := scopes[row.ID]
		scope.Scripts = "disabled"
		scope.Roles = slices.AppendSeq([]string{}, slices.Values(scope.Roles))
		scope.Roles = slices.DeleteFunc(scope.Roles, func(role string) bool { return !roles[role] })
		row.Scope = scope
		row.PermittedTargets = targets
		row.On = len(scope.Roles)
		if scope.NewChats {
			row.On++
		}
		row.Off = len(targets) - row.On
	}
	return rows, nil
}

func (h *Handler) setOrgSkillScope(w http.ResponseWriter, r *http.Request) {
	v, ok := h.orgRoleCaller(w, r)
	if !ok {
		return
	}
	if !v.Operator {
		h.fail(w, http.StatusForbidden, "only the operator can change an organization skill scope")
		return
	}
	revision, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body struct {
		NewChats *bool    `json:"new_chats"`
		Roles    []string `json:"roles"`
		Scripts  string   `json:"scripts"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.NewChats == nil || body.Roles == nil || body.Scripts != "disabled" {
		h.fail(w, http.StatusUnprocessableEntity, "send new_chats, roles, and scripts set to disabled")
		return
	}
	rows, err := h.orgSkillsWithScope()
	if h.failed(w, err) {
		return
	}
	id := r.PathValue("id")
	for _, row := range rows {
		if row.ID != id {
			continue
		}
		slices.Sort(body.Roles)
		body.Roles = slices.Compact(body.Roles)
		for _, role := range body.Roles {
			if !slices.Contains(row.PermittedTargets[1:], role) {
				h.fail(w, http.StatusUnprocessableEntity, "role must be on the organization roster")
				return
			}
		}
		clearPhase(w)
		next, err := h.config.Store.SetOrgSkillScope(id, revision, factory.OrgSkillScope{
			NewChats: *body.NewChats, Roles: body.Roles, Scripts: body.Scripts,
		})
		if errors.Is(err, store.ErrOrgSkillScopeRevision) {
			h.fail(w, http.StatusConflict, err.Error())
			return
		}
		if !h.failed(w, err) {
			h.write(w, http.StatusOK, next)
		}
		return
	}
	h.fail(w, http.StatusNotFound, "skill not found")
}

func (h *Handler) chatSkills(ws factory.OrgWorkstream, seat agentSeat, persona *AgentPersona) ([]api.OrgSkill, error) {
	if seat.chat == "" {
		return nil, nil
	}
	policy, err := h.projectTeamResourcePolicy(ws)
	if err != nil {
		return nil, err
	}
	if persona != nil && !policy.Allows("roles", persona.ID) {
		return nil, errors.New("the team does not permit this agent role")
	}
	meta, ok := readChatMeta(h.chatDir(seat.ws, seat.person, seat.chat))
	if !ok || (len(meta.DefaultSkills) == 0 && persona == nil) {
		return nil, nil
	}
	rows, err := h.orgSkillsWithScope()
	if err != nil {
		return nil, err
	}
	var out []api.OrgSkill
	size := 0
	for _, row := range rows {
		if !policy.Allows("skills", row.ID) {
			continue
		}
		if !slices.Contains(meta.DefaultSkills, row.ID) && (persona == nil || !slices.Contains(row.Scope.Roles, persona.ID)) {
			continue
		}
		size += len(row.Body) + len(row.Name)
		if size > 16000 {
			return nil, errors.New("enabled organization skills exceed the chat instruction limit")
		}
		out = append(out, row)
	}
	return out, nil
}

func (h *Handler) recordChatSkillUsage(run AgentTurn) {
	revisions := make(map[string]int, len(run.Skills))
	for _, row := range run.Skills {
		revisions[row.ID] = row.Revision
	}
	use := factory.OrgSkillUse{
		Turn: run.Turn, Chat: run.Chat, Workstream: run.Workstream,
		At: h.clock().UTC().Format(time.RFC3339Nano), Skills: revisions,
	}
	if err := h.config.Store.AddOrgSkillUse(run.Asker, use); err != nil {
		h.addAgentEntry(agentSeat{run.Workstream, run.Asker, run.Chat}, api.AgentEntry{
			Kind: api.AgentEntryNote, Text: "Skill usage could not be saved.", Turn: run.Turn,
		})
	}
}

func (h *Handler) readOrgSkillUsage(w http.ResponseWriter, r *http.Request) {
	v, ok := h.orgRoleCaller(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	revision, err := strconv.Atoi(q.Get("revision"))
	if err != nil || revision < 1 {
		h.fail(w, http.StatusUnprocessableEntity, "revision must name the skill revision you read")
		return
	}
	var after, before time.Time
	if raw := q.Get("from"); raw != "" {
		after, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			h.fail(w, http.StatusUnprocessableEntity, "from must be an RFC3339 time")
			return
		}
	}
	if raw := q.Get("to"); raw != "" {
		before, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil || (!after.IsZero() && !before.After(after)) {
			h.fail(w, http.StatusUnprocessableEntity, "to must be an RFC3339 time after from")
			return
		}
	}
	id := r.PathValue("id")
	skills, err := h.provisionedSkills()
	if h.failed(w, err) {
		return
	}
	i := slices.IndexFunc(skills, func(skill api.OrgSkill) bool { return skill.ID == id })
	if i < 0 {
		h.fail(w, http.StatusNotFound, "skill not found")
		return
	}
	if skills[i].Revision != revision {
		h.fail(w, http.StatusConflict, "skill revision has changed")
		return
	}
	rows, err := h.config.Store.OrgSkillUsage(v.Handle)
	if h.failed(w, err) {
		return
	}
	projects, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	slices.SortFunc(rows, func(a, b factory.OrgSkillUse) int { return cmp.Compare(b.Turn, a.Turn) })
	out := api.OrgSkillUsage{Uses: []api.OrgSkillUsageRow{}}
	cursor := q.Get("cursor")
	visible := make(map[string]bool)
	for _, row := range rows {
		if row.Skills[id] != revision || (cursor != "" && row.Turn >= cursor) {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, row.At)
		if err != nil || at.Before(after) || (!before.IsZero() && !at.Before(before)) {
			continue
		}
		key := row.Workstream + "/" + row.Chat
		allowed, checked := visible[key]
		if !checked {
			project, ok := projects[row.Workstream]
			if ok && chatIDPattern.MatchString(row.Chat) {
				resource, found, err := h.config.Store.Resource(chatKind, row.Chat)
				if h.failed(w, err) {
					return
				}
				allowed = found && resource.Owner.ID == v.Handle && chatLocationValid(resource) &&
					resource.Parent == workstreamResource(project).ref && can(v, h.resourceItem(resource, project), acl.VerbView)
			}
			visible[key] = allowed
		}
		if !allowed {
			continue
		}
		if len(out.Uses) == 50 {
			out.NextCursor = out.Uses[49].Turn
			break
		}
		out.Uses = append(out.Uses, api.OrgSkillUsageRow{Turn: row.Turn, Chat: row.Chat, Workstream: row.Workstream, At: row.At})
	}
	h.write(w, http.StatusOK, out)
}
