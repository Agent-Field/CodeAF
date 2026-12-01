package serve

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) orgTeamCollectionRoutes() {
	h.route("/v1/teams/{id}/collections", map[string]http.HandlerFunc{http.MethodGet: h.readTeamCollections, http.MethodPost: h.writeTeamCollection})
	h.route("/v1/teams/{id}/collections/{collection}", map[string]http.HandlerFunc{http.MethodGet: h.readTeamCollections, http.MethodPut: h.writeTeamCollection, http.MethodDelete: h.writeTeamCollection})
}

func (h *Handler) teamCollectionViewer(w http.ResponseWriter, r *http.Request) (Viewer, store.Team, bool) {
	v, team, ok := h.orgTeamStateTarget(w, r)
	if !ok {
		return v, team, false
	}
	if !slices.Contains(team.Members, v.Handle) {
		h.fail(w, http.StatusForbidden, "only team members can use its collections")
		return v, team, false
	}
	return v, team, true
}

func (h *Handler) readTeamCollections(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.teamCollectionViewer(w, r)
	if !ok {
		return
	}
	id := r.PathValue("collection")
	if id != "" {
		policy, err := h.config.Store.OrgTeamResourcePolicy(team.ID)
		if h.failed(w, err) {
			return
		}
		if !policy.Allows("collections", id) {
			h.teamResourceRefused(w, store.ErrOrgTeamResourceDenied)
			return
		}
	}
	rows, err := h.config.Store.OrgTeamCollections(team.ID, true)
	if h.failed(w, err) {
		return
	}
	projects, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	for i := range rows {
		row := &rows[i]
		row.Organization = h.factory.Address
		row.Projects = slices.DeleteFunc(row.Projects, func(id string) bool {
			ws, found := projects[id]
			return !found || ws.Owner.Kind != factory.ShareToTeam || ws.Owner.ID != team.ID || !v.canSee(ws)
		})
		if row.Projects == nil {
			row.Projects = []string{}
		}
		if id != "" && row.ID == id {
			h.write(w, http.StatusOK, row)
			return
		}
	}
	if id != "" {
		h.fail(w, http.StatusNotFound, store.ErrTeamCollectionMissing.Error())
		return
	}
	slices.SortFunc(rows, func(a, b factory.OrgTeamCollection) int { return cmp.Compare(a.ID, b.ID) })
	h.write(w, http.StatusOK, factory.OrgTeamCollections{Collections: rows})
}

func (h *Handler) writeTeamCollection(w http.ResponseWriter, r *http.Request) {
	v, team, ok := h.teamCollectionViewer(w, r)
	if !ok {
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	create, remove := r.Method == http.MethodPost, r.Method == http.MethodDelete
	next := factory.OrgTeamCollection{Organization: h.factory.Address, ID: r.PathValue("collection"), Team: team.ID, Owner: v.Handle, Projects: []string{}}
	if !remove {
		var body struct {
			Name     string   `json:"name"`
			Projects []string `json:"projects,omitempty"`
		}
		if !h.decode(w, r, &body, false) {
			return
		}
		next.Name = strings.TrimSpace(body.Name)
		if plainWords("name", next.Name, 1, 120) != nil || len(body.Projects) > 200 {
			h.fail(w, http.StatusUnprocessableEntity, "send a collection name and up to 200 project IDs")
			return
		}
		next.Projects = append(next.Projects, body.Projects...)
		slices.Sort(next.Projects)
		next.Projects = slices.Compact(next.Projects)
	}
	if create {
		key := r.Header.Get("Idempotency-Key")
		if len(key) > 128 || strings.ContainsFunc(key, unicode.IsControl) {
			h.fail(w, http.StatusUnprocessableEntity, "invalid collection idempotency key")
			return
		}
		if key != "" {
			digest := sha256.Sum256([]byte(team.ID + "\x00" + v.Handle + "\x00" + key))
			next.ID = "tc_" + hex.EncodeToString(digest[:16])
		} else {
			id, err := cell.NewID(h.clock())
			if h.failed(w, err) {
				return
			}
			next.ID = "tc_" + id
		}
	}
	clearPhase(w)
	saved, err := h.config.Store.SaveOrgTeamCollection(next, rev, create, remove, func(ws factory.OrgWorkstream, access store.TeamCollectionAccess) bool {
		// Use only authorization facts from the guarded transaction here.
		current := v
		rules := *v.acc
		rules.policy, current.Teams = access.Policy, access.Teams
		rules.now = func() time.Time { return h.clock() }
		rules.grants = func(_, id string) []acl.Grant { return access.Grants[id] }
		current.acc = &rules
		return current.canSee(ws)
	})
	switch {
	case errors.Is(err, store.ErrTeamCollectionMissing):
		h.fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrTeamCollectionRevision):
		h.fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrTeamCollectionOwner):
		h.fail(w, http.StatusForbidden, err.Error())
	default:
		if h.teamResourceRefused(w, err) {
			return
		}
		if remove {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		status := http.StatusOK
		if create {
			status = http.StatusCreated
		}
		h.write(w, status, saved)
	}
}
