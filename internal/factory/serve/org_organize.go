package serve

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const organizeMaxItems = 30

var (
	errOrganizeMissing = errors.New("organize scope is not visible")
	errOrganizeDenied  = errors.New("the destination cannot see these private chat outputs")
	errOrganizeStale   = errors.New("the organize plan is no longer current")
	errOrganizeScope   = errors.New("select a space, a chat and a different project with up to 30 output IDs")
)

type orgOrganizePlan struct {
	mu      sync.Mutex
	plan    api.OrgOrganizePlan
	owner   string
	applied *api.OrgOrganizeApplied
}

type orgOrganizePlans struct {
	mu         sync.Mutex
	byApproval map[string]*orgOrganizePlan
}

func (h *Handler) orgOrganizeRoutes() {
	h.route("/v1/organize/preview", map[string]http.HandlerFunc{http.MethodPost: h.previewOrgOrganize})
	h.route("/v1/organize/apply", map[string]http.HandlerFunc{http.MethodPost: h.applyOrgOrganize})
	h.organizeSuggestRoutes()
}

func (h *Handler) orgOrganizeFailed(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, errOrganizeMissing):
		h.fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errOrganizeDenied):
		h.fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errOrganizeStale):
		h.fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, errOrganizeScope):
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
	default:
		return h.failed(w, err)
	}
	return true
}

func (h *Handler) organizeProposal(v Viewer, scope api.OrgOrganizeScope) (api.OrgOrganizePlan, error) {
	out := api.OrgOrganizePlan{Scope: scope, Items: []api.OrgOrganizeItem{}}
	if scope.Source == "" || scope.Project == "" || scope.Source == scope.Project || !chatIDPattern.MatchString(scope.Chat) || len(scope.Files) > organizeMaxItems {
		return out, errOrganizeScope
	}
	st := h.config.Store
	source, found, err := st.Workstream(scope.Source)
	if err != nil {
		return out, err
	}
	if !found || !source.Space || source.Owner.Kind != factory.ShareToPerson || source.Owner.ID != v.Handle || !v.canSee(source) {
		return out, errOrganizeMissing
	}
	dest, found, err := st.Workstream(scope.Project)
	if err != nil {
		return out, err
	}
	if !found || dest.Space || dest.ArchivedAt != nil || !v.canSee(dest) {
		return out, errOrganizeMissing
	}
	chat, found, err := st.Resource(chatKind, scope.Chat)
	if err != nil {
		return out, err
	}
	if !found || chat.Owner.ID != v.Handle || chat.Parent != workstreamResource(source).ref ||
		!chatLocationValid(chat) || !can(v, h.resourceItem(chat, source), acl.VerbView) {
		return out, errOrganizeMissing
	}
	// The output still lives in My space. Even an editor cannot use a
	// shortcut to expose it to a broader project audience.
	if !v.canWrite(dest) || !dest.Private || dest.Owner != source.Owner ||
		!v.acc.audienceOf(workstreamItem(source)).Equal(v.acc.audienceOf(workstreamItem(dest))) {
		return out, errOrganizeDenied
	}
	files, err := st.WorkstreamFiles(source.ID)
	if err != nil {
		return out, err
	}
	out.SourceRevision, out.Revision = source.Rev, dest.Rev
	for _, f := range files {
		if f.DeletedAt != nil || f.FromChat != scope.Chat || (len(scope.Files) != 0 && !slices.Contains(scope.Files, f.ID)) {
			continue
		}
		switch f.Kind {
		case factory.FileDocument, factory.FileUpload, factory.FileLink:
			out.Items = append(out.Items, api.OrgOrganizeItem{ID: f.ID, Name: f.Name, Revision: f.Rev, Action: "link"})
		}
	}
	if len(out.Items) > organizeMaxItems || (len(scope.Files) != 0 && len(out.Items) != len(scope.Files)) {
		return out, errOrganizeScope
	}
	slices.SortFunc(out.Items, func(a, b api.OrgOrganizeItem) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (h *Handler) previewOrgOrganize(w http.ResponseWriter, r *http.Request) {
	v, ok := h.orgRoleCaller(w, r)
	if !ok {
		return
	}
	var scope api.OrgOrganizeScope
	if !h.decode(w, r, &scope, false) {
		return
	}
	plan, err := h.organizeProposal(v, scope)
	if h.orgOrganizeFailed(w, err) {
		return
	}
	if len(plan.Items) == 0 {
		h.write(w, http.StatusOK, plan)
		return
	}
	if !h.keepOrganizePlan(&plan, v.Handle) {
		h.fail(w, http.StatusTooManyRequests, "too many outstanding Organize plans")
		return
	}
	h.write(w, http.StatusOK, plan)
}

func (h *Handler) keepOrganizePlan(plan *api.OrgOrganizePlan, owner string) bool {
	plans := &h.organizePlans
	plans.mu.Lock()
	defer plans.mu.Unlock()
	if plans.byApproval == nil {
		plans.byApproval = make(map[string]*orgOrganizePlan)
	}
	now := h.clock().UTC()
	for key, entry := range plans.byApproval {
		if !now.Before(entry.plan.ExpiresAt) {
			delete(plans.byApproval, key)
		}
	}
	if len(plans.byApproval) >= 256 {
		return false
	}
	plan.Approval = rand.Text()
	plan.ExpiresAt = now.Add(2 * time.Minute)
	plans.byApproval[plan.Approval] = &orgOrganizePlan{plan: *plan, owner: owner}
	return true
}

func (h *Handler) applyOrgOrganize(w http.ResponseWriter, r *http.Request) {
	v, ok := h.orgRoleCaller(w, r)
	if !ok {
		return
	}
	revision, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body struct {
		Approval  string `json:"approval"`
		Confirmed bool   `json:"confirmed"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	if !body.Confirmed || body.Approval == "" {
		h.fail(w, http.StatusUnprocessableEntity, "confirm a reviewed Organize plan")
		return
	}
	plans := &h.organizePlans
	plans.mu.Lock()
	entry := plans.byApproval[body.Approval]
	plans.mu.Unlock()
	if entry == nil || entry.owner != v.Handle {
		h.orgOrganizeFailed(w, errOrganizeMissing)
		return
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	plan := entry.plan
	now := h.clock().UTC()
	if !now.Before(plan.ExpiresAt) || plan.Revision != revision {
		h.orgOrganizeFailed(w, errOrganizeStale)
		return
	}
	clearPhase(w)
	applied := api.OrgOrganizeApplied{Project: plan.Scope.Project, Receipts: []api.OrgOrganizeReceipt{}}
	if entry.applied != nil {
		_, err := h.organizeProposal(v, plan.Scope)
		if !h.orgOrganizeFailed(w, err) {
			h.write(w, http.StatusOK, *entry.applied)
		}
		return
	}
	var created []api.OrgOrganizeReceipt
	_, err := h.config.Store.EditWorkstreamFiles(plan.Scope.Project, now.Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		// File and project writes share the store's writer lock. Refresh the
		// resource and access checks inside that lock before making links.
		v.acc = h.access()
		current, err := h.organizeProposal(v, plan.Scope)
		if err != nil {
			return nil, false, err
		}
		if current.Revision != plan.Revision || current.SourceRevision != plan.SourceRevision || !slices.Equal(current.Items, plan.Items) {
			return nil, false, errOrganizeStale
		}
		changed := []string{}
		for _, item := range plan.Items {
			digest := sha256.Sum256([]byte(plan.Scope.Source + "\x00" + item.ID + "\x00" + plan.Scope.Project))
			id := "ol_" + hex.EncodeToString(digest[:16])
			link, exists := files[id]
			if exists && (link.DeletedAt != nil || link.Target == nil || link.Target.File != item.ID || link.Target.WS != plan.Scope.Source) {
				return nil, false, errOrganizeStale
			}
			rev := link.Rev
			if !exists {
				files[id] = factory.WorkstreamFile{Kind: factory.FileShortcut, Name: "Linked output", ChangedAt: now, CreatedAt: now, ChangedBy: v.Handle,
					MadeBy: factory.FileMaker{Kind: factory.MakerPerson, ID: v.Handle, Name: v.Handle},
					Target: &factory.FileTarget{WS: plan.Scope.Source, File: item.ID}}
				changed = append(changed, id)
				rev = 1
				created = append(created, api.OrgOrganizeReceipt{ID: item.ID, Link: id, Revision: rev})
			}
			applied.Receipts = append(applied.Receipts, api.OrgOrganizeReceipt{ID: item.ID, Link: id, Revision: rev})
		}
		return changed, false, nil
	})
	if h.orgOrganizeFailed(w, err) {
		return
	}
	entry.applied = &applied
	if ws, found, err := h.config.Store.Workstream(plan.Scope.Project); err == nil && found {
		for _, receipt := range created {
			h.recordWorkstream(r, ws.ID, "added file", receipt.Link)
			h.publishWorkstreamPart(ws, api.PartFiles, receipt.Link, v.Handle, receipt.Revision, false)
		}
	}
	h.write(w, http.StatusOK, applied)
}
