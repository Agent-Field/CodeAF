package serve

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func (h *Handler) orgSkillRoutes() {
	h.read("/v1/skills", h.listOrgSkills)
	h.read("/v1/skills/{id}", h.readOrgSkill)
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
		// Provisioned text-only skills have no supporting files.
		row.Files = []string{}
	}
	return rows, nil
}

func (h *Handler) listOrgSkills(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.orgRoleCaller(w, r); !ok {
		return
	}
	rows, err := h.provisionedSkills()
	if h.failed(w, err) {
		return
	}
	cursor := r.URL.Query().Get("cursor")
	out := api.OrgSkillCatalog{Skills: []api.OrgSkillSummary{}}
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
	rows, err := h.provisionedSkills()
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
