package serve

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var errProjectSourceRead = errors.New("This project's agent read scope restricts that source.")

func (h *Handler) projectAgentReadScope(w http.ResponseWriter, r *http.Request) {
	ws, viewer, ok := h.findWorkstream(w, r)
	if !ok || h.spaceRefused(w, ws) {
		return
	}
	if r.Method == http.MethodPut {
		ws, ok = h.saveProjectAgentReadScope(w, r, ws, viewer)
		if !ok {
			return
		}
	}
	inherited, err := h.projectReadScopes(ws.Parent)
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, api.ProjectAgentReadScope{Rev: ws.Rev, Scope: ws.AgentReadScope, Inherited: len(inherited) > 0})
	}
}

func (h *Handler) saveProjectAgentReadScope(w http.ResponseWriter, r *http.Request, ws factory.OrgWorkstream, viewer Viewer) (factory.OrgWorkstream, bool) {
	if viewer.Agent != nil || !viewer.canWrite(ws) {
		h.fail(w, http.StatusForbidden, errWorkstreamNoWrite.Error())
		return ws, false
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return ws, false
	}
	var body struct {
		Scope json.RawMessage `json:"scope"`
	}
	if !h.decode(w, r, &body, false) {
		return ws, false
	}
	var scope *factory.AgentReadScope
	if json.Unmarshal(body.Scope, &scope) != nil || !validProjectReadScope(scope) {
		h.fail(w, http.StatusUnprocessableEntity, "scope must be null or contain file_ids, repository_ids and collection_ids")
		return ws, false
	}
	if scope != nil && !h.serverAgentServed() {
		h.fail(w, http.StatusConflict, "Project agent read scopes require server-run agents.")
		return ws, false
	}
	_, saved, err := h.editPart(ws.ID, viewer, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
		if cur.Rev != rev {
			return false, errWorkstreamStale
		}
		cur.AgentReadScope = scope
		return true, nil
	})
	if h.workstreamRefused(w, err) {
		return ws, false
	}
	h.recordWorkstream(r, saved.ID, "changed agent read scope", "")
	h.publishWorkstreamPart(saved, api.PartWorkstream, "", h.orgActor(r), saved.Rev, false)
	return saved, true
}

func validProjectReadScope(scope *factory.AgentReadScope) bool {
	if scope == nil {
		return true
	}
	return validProjectSourceIDs(scope.FileIDs) && validProjectSourceIDs(scope.RepositoryIDs) &&
		validProjectSourceIDs(scope.CollectionIDs)
}

func validProjectSourceIDs(ids []string) bool {
	if ids == nil || len(ids) > workstreamListMost {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || len(id) > workstreamNameMost || strings.TrimSpace(id) != id || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

type projectReadScopes []*factory.AgentReadScope

func (h *Handler) projectReadScopes(id string) (projectReadScopes, error) {
	return h.visitProjectReadScopes(id, nil)
}

func (h *Handler) visitProjectReadScopes(id string, visit func(factory.OrgWorkstream)) (projectReadScopes, error) {
	var scopes projectReadScopes
	seen := map[string]bool{}
	for id != "" {
		if seen[id] {
			return nil, errProjectSourceRead
		}
		seen[id] = true
		ws, found, err := h.config.Store.Workstream(id)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, errWorkstreamGone
		}
		if visit != nil {
			visit(ws)
		}
		if ws.AgentReadScope != nil {
			scopes = append(scopes, ws.AgentReadScope)
		}
		id = ws.Parent
	}
	return scopes, nil
}

func (scopes projectReadScopes) allows(kind, id string) bool {
	for _, scope := range scopes {
		var allowed []string
		switch kind {
		case "file":
			allowed = scope.FileIDs
		case "repo":
			allowed = scope.RepositoryIDs
		case "collection":
			allowed = scope.CollectionIDs
		default:
			return false
		}
		if !slices.Contains(allowed, id) {
			return false
		}
	}
	return true
}

func (scopes projectReadScopes) allowsFile(file factory.WorkstreamFile) bool {
	return scopes.allows("file", file.ID) &&
		(file.Kind != factory.FileRepo || scopes.allows("repo", file.Repo)) &&
		(file.Target == nil || scopes.allows("file", file.Target.File))
}

// CanReadProjectSource checks the current project and ancestor source policy.
func (d *agentDoor) CanReadProjectSource(_ context.Context, kind, id string) bool {
	scopes, err := d.readableProjectScopes(nil)
	return err == nil && scopes.allows(kind, id)
}

// ProjectSourceSessionKey separates saved context when its source permissions change.
func (d *agentDoor) ProjectSourceSessionKey(context.Context) (string, error) {
	key, _, err := d.projectSourcePolicy()
	return key, err
}

func (d *agentDoor) projectSourcePolicy() (string, bool, error) {
	var restricted []string
	type generation struct {
		Project string `json:"project"`
		Number  uint64 `json:"generation"`
	}
	var generations []generation
	var visit func(factory.OrgWorkstream)
	if d.readsForTask() {
		visit = func(ws factory.OrgWorkstream) {
			if ws.TaskPageReadGeneration != 0 {
				generations = append(generations, generation{ws.ID, ws.TaskPageReadGeneration})
			}
			for _, page := range ws.Pages {
				if taskPageRestricted(page) {
					restricted = append(restricted, ws.ID+":"+page.ID)
				}
			}
		}
	}
	scopes, err := d.readableProjectScopes(visit)
	allowlisted := len(scopes) > 0
	if err != nil || !allowlisted && len(restricted) == 0 && len(generations) == 0 {
		return "", false, err
	}
	var policy any = scopes
	if len(restricted) != 0 || len(generations) != 0 {
		slices.Sort(restricted)
		policy = struct {
			Scopes      projectReadScopes `json:"allowlists"`
			Restricted  []string          `json:"restricted_task_pages"`
			Generations []generation      `json:"task_page_read_generations,omitempty"`
		}{scopes, restricted, generations}
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return "", false, err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), allowlisted, nil
}

func (d *agentDoor) restrictProjectRead(ws *factory.OrgWorkstream) error {
	scopes, err := d.h.projectReadScopes(d.id)
	if err != nil {
		return err
	}
	if d.readsForTask() {
		ws.Pages = slices.DeleteFunc(slices.Clone(ws.Pages), taskPageRestricted)
	}
	if len(scopes) == 0 {
		return nil
	}
	pages, err := d.h.liveProjectPages(*ws, scopes)
	if err != nil {
		return err
	}
	ws.Pages = slices.DeleteFunc(slices.Clone(ws.Pages), func(p factory.WorkstreamPage) bool { return !pages[p.ID] })
	ws.Sources = slices.DeleteFunc(slices.Clone(ws.Sources), func(s factory.WorkstreamSource) bool {
		return s.Kind != "repo" || !scopes.allows("repo", s.Ref)
	})
	ws.Links = nil
	return nil
}

func (h *Handler) liveProjectPages(ws factory.OrgWorkstream, scopes projectReadScopes) (map[string]bool, error) {
	files, err := h.foldFiles(ws)
	if err != nil {
		return nil, err
	}
	pages := map[string]bool{}
	for _, file := range files {
		if file.PageID != "" && file.DeletedAt == nil && scopes.allowsFile(file) {
			pages[file.PageID] = true
		}
	}
	return pages, nil
}

func (d *agentDoor) canReadCanvas(ws factory.OrgWorkstream, id string) bool {
	scopes, err := d.h.projectReadScopes(d.id)
	if err != nil {
		return false
	}
	if len(scopes) == 0 {
		return true
	}
	f, found := d.canvasFileOf(ws, id)
	return found && scopes.allowsFile(f)
}

func (d *agentDoor) scopeAllowsTask(scopes projectReadScopes, task factory.WorkstreamTask) bool {
	if len(scopes) == 0 || task.DoneBy.Job == 0 {
		return true
	}
	job, err := d.h.config.Store.GetSaved(task.DoneBy.Job)
	return err == nil && scopes.allows("repo", itemRepo(job))
}

func (d *agentDoor) readableProjectScopes(visit func(factory.OrgWorkstream)) (projectReadScopes, error) {
	ws, found, err := d.h.config.Store.Workstream(d.id)
	if err != nil {
		return nil, err
	}
	if !found || !d.viewer().canSee(ws) {
		return nil, errWorkstreamGone
	}
	return d.h.visitProjectReadScopes(d.id, visit)
}

// stampAgentSourceScope pins the policy for the packet and separately records whether it limits external sources.
func stampAgentSourceScope(run *AgentTurn) (string, error) {
	door, ok := run.Door.(interface {
		projectSourcePolicy() (string, bool, error)
	})
	if !ok {
		return "", nil
	}
	key, allowlisted, err := door.projectSourcePolicy()
	if err != nil {
		return "", err
	}
	run.SourceScopeKey = &key
	run.SourceAllowlisted = allowlisted
	if allowlisted {
		run.Skills = nil
	}
	return key, nil
}
