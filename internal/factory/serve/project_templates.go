package serve

import (
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var projectTemplateID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

type projectTemplatePreview struct {
	space, template, person, name string
	rev, spaceRev, policyRev      int
	owner                         factory.WorkstreamOwner
	activate                      bool
	expires                       time.Time
}

type projectTemplatePreviews struct {
	sync.Mutex
	items map[string]projectTemplatePreview
}

func (h *Handler) projectTemplateRoutes() {
	h.route("/v1/workstreams/{id}/templates", map[string]http.HandlerFunc{http.MethodGet: h.listProjectTemplates})
	h.route("/v1/workstreams/{id}/templates/{template}", map[string]http.HandlerFunc{http.MethodPut: h.saveProjectTemplate})
	h.route("/v1/workstreams/{id}/templates/{template}/apply", map[string]http.HandlerFunc{http.MethodPost: h.applyProjectTemplate})
}

func (h *Handler) listProjectTemplates(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	list, err := h.config.Store.ProjectTemplates(ws.ID)
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, api.ProjectTemplates{Templates: list})
	}
}

func (h *Handler) saveProjectTemplate(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	if v.Handle == "" || isBotCall(r) || !v.stewards(ws) {
		h.fail(w, http.StatusForbidden, "only the space's steward saves its project templates")
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body struct {
		Name     string                       `json:"name"`
		Headings []string                     `json:"headings"`
		Rules    *factory.WorkstreamRules     `json:"rules,omitempty"`
		Orders   []factory.WorkstreamOrderNew `json:"orders"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	t := factory.ProjectTemplate{Space: ws.ID, ID: r.PathValue("template"), Name: strings.TrimSpace(body.Name),
		Headings: nonNil(body.Headings), Rules: body.Rules, Orders: nonNil(body.Orders)}
	if err := cleanProjectTemplate(&t, h.clock()); h.taskRefused(w, err) {
		return
	}
	saved, err := h.config.Store.SaveProjectTemplate(t, rev, ws.Rev, v.acc.rules().Rev)
	if !h.templateRefused(w, err) {
		h.write(w, http.StatusOK, saved)
	}
}

func cleanProjectTemplate(t *factory.ProjectTemplate, now time.Time) error {
	if !projectTemplateID.MatchString(t.ID) || t.Name == "" || len(t.Name) > 160 ||
		len(t.Headings) > 40 || len(t.Orders) > factory.WorkstreamOrdersMost {
		return factory.TaskInvalid("name a template with at most 40 headings and a supported number of orders")
	}
	headings := map[string]bool{}
	for i, heading := range t.Headings {
		heading = strings.TrimSpace(heading)
		key := strings.ToLower(heading)
		if heading == "" || len(heading) > 120 || headings[key] {
			return factory.TaskInvalid("headings must be named and unique")
		}
		headings[key], t.Headings[i] = true, heading
	}
	for _, order := range t.Orders {
		if math.IsNaN(order.BudgetPerRunUSD) || math.IsInf(order.BudgetPerRunUSD, 0) {
			return factory.TaskInvalid("an automation needs a finite budget")
		}
		if _, err := factory.NewWorkstreamOrder("", "", order, factory.PersonRef{}, now); err != nil {
			return err
		}
	}
	if t.Rules != nil {
		rules := *t.Rules
		if err := factory.CleanRules(&rules); err != nil {
			return factory.TaskInvalid(err.Error())
		}
		t.Rules = &rules
	}
	return nil
}

func (h *Handler) templateRefused(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, store.ErrProjectTemplateStale):
		h.fail(w, http.StatusPreconditionFailed, err.Error())
	case errors.Is(err, store.ErrProjectTemplateGone):
		h.fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrProjectTemplatesFull):
		h.fail(w, http.StatusConflict, err.Error())
	default:
		var stale *store.ErrPolicyStale
		if errors.As(err, &stale) {
			h.accessFailed(w, err)
			return true
		}
		return h.workstreamRefused(w, err)
	}
	return true
}

func (h *Handler) applyProjectTemplate(w http.ResponseWriter, r *http.Request) {
	space, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	if v.Handle == "" || isBotCall(r) || space.ArchivedAt != nil {
		h.fail(w, http.StatusForbidden, "apply needs a signed-in person and a live space")
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body api.ProjectTemplateApply
	if !h.decode(w, r, &body, false) {
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		h.fail(w, http.StatusUnprocessableEntity, "name the new project")
		return
	}
	owner, err := h.cleanOwner(body.Owner)
	if err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if !v.Operator && !(owner.Kind == api.OwnerPerson && owner.ID == v.Handle) && !(owner.Kind == api.OwnerTeam && v.Teams[owner.ID]) {
		h.fail(w, http.StatusForbidden, "you can make a project owned by you or by a team you are in")
		return
	}
	templates, err := h.config.Store.ProjectTemplates(space.ID)
	if h.failed(w, err) {
		return
	}
	id := r.PathValue("template")
	at := slices.IndexFunc(templates, func(t factory.ProjectTemplate) bool { return t.ID == id })
	if at < 0 {
		h.templateRefused(w, store.ErrProjectTemplateGone)
		return
	}
	t := templates[at]
	if rev != t.Rev {
		h.templateRefused(w, store.ErrProjectTemplateStale)
		return
	}
	now := h.clock().UTC()
	want := projectTemplatePreview{space: space.ID, template: id, person: v.Handle, name: name,
		rev: rev, spaceRev: space.Rev, policyRev: v.acc.rules().Rev, owner: owner, activate: body.Activate}
	result := api.ProjectTemplateResult{Template: t, Name: name, Owner: owner, Activate: body.Activate,
		Orders: []api.WorkstreamOrder{}}
	project, orders, grant, err := h.buildTemplateProject(t, want, v, now)
	if h.workstreamRefused(w, err) {
		return
	}
	// The preview describes exactly the effective rules and order switches.
	result.Template.Rules = project.Rules
	for _, o := range orders {
		result.Orders = append(result.Orders, orderView(o, project.RulesOrDefault(), now))
	}
	book := &h.projectTemplatePreviews
	book.Lock()
	defer book.Unlock()
	if body.Preview {
		h.keepTemplatePreview(w, book, want, result, now)
		return
	}
	if body.Activate && !body.ApproveActivation {
		h.fail(w, http.StatusConflict, "explicitly approve the activation in this preview")
		return
	}
	approved, found := book.items[body.PreviewID]
	want.expires = approved.expires
	if !found || !h.clock().Before(approved.expires) || want != approved {
		h.fail(w, http.StatusConflict, "approve a current preview for this exact project")
		return
	}
	if body.Activate && len(orders) > 0 && !h.serverAgentServed() {
		h.fail(w, http.StatusConflict, errOrdersNotRun.Error())
		return
	}
	if err := h.config.Store.ApplyProjectTemplate(t, space.Rev, want.policyRev, project, orders, grant); h.templateRefused(w, err) {
		return
	}
	delete(book.items, body.PreviewID)
	h.recordWorkstream(r, project.ID, "applied project template", t.ID)
	h.publishWorkstreams(api.EventWorkstreamChanged, h.orgActor(r), nil, project)
	h.scheduleOrderTimer()
	view, err := h.workstreamBody(r, project, v)
	if h.failed(w, err) {
		return
	}
	result.Project = &view
	h.write(w, http.StatusCreated, result)
}

func (h *Handler) keepTemplatePreview(w http.ResponseWriter, book *projectTemplatePreviews, want projectTemplatePreview, result api.ProjectTemplateResult, now time.Time) {
	for id, old := range book.items {
		if !now.Before(old.expires) {
			delete(book.items, id)
		}
	}
	if len(book.items) >= 128 {
		h.fail(w, http.StatusTooManyRequests, "too many pending project previews")
		return
	}
	if book.items == nil {
		book.items = map[string]projectTemplatePreview{}
	}
	want.expires = now.Add(5 * time.Minute)
	result.PreviewID, result.ExpiresAt = h.newTaskID("preview_")(), &want.expires
	book.items[result.PreviewID] = want
	h.write(w, http.StatusOK, result)
}

func (h *Handler) buildTemplateProject(t factory.ProjectTemplate, p projectTemplatePreview, v Viewer, now time.Time) (factory.OrgWorkstream, []factory.WorkstreamOrder, *acl.Grant, error) {
	id, err := cell.NewID(now)
	if err != nil {
		return factory.OrgWorkstream{}, nil, nil, err
	}
	ws := factory.OrgWorkstream{ID: workstreamIDPrefix + id, Rev: 1, Name: p.name, Owner: p.owner,
		CreatedAt: now, UpdatedAt: now, CreatedBy: p.person, Steward: p.person, Stage: api.WorkstreamShaping,
		Pages: []factory.WorkstreamPage{defaultOverviewPage()}, TaskHeadings: t.Headings}
	visibility := v.acc.rules().Visibility(ItemWorkstream)
	ws.Private = visibility == acl.Private
	if ws.Private && ws.Owner.Kind != api.OwnerPerson {
		return ws, nil, nil, errPrivateShape
	}
	// Templates can copy rules about what the project does. Authority to
	// spend or send is granted separately through the normal project controls.
	if t.Rules != nil {
		rules := factory.DefaultRules(p.person)
		rules.Said, rules.AsksBefore = t.Rules.Said, t.Rules.AsksBefore
		ws.Rules = &rules
	}
	if err := cleanWorkstream(&ws, p.person, now); err != nil {
		return ws, nil, nil, workstreamInvalid(err.Error())
	}
	var orders []factory.WorkstreamOrder
	for _, in := range t.Orders {
		on := p.activate && (in.On == nil || *in.On)
		in.On = &on
		order, err := factory.NewWorkstreamOrder(ws.ID, h.newTaskID(factory.ServerOrderPrefix)(), in,
			factory.PersonRef{ID: p.person, Name: h.personNames()(p.person)}, now)
		if err != nil {
			return ws, nil, nil, workstreamInvalid(err.Error())
		}
		order.TrustOverride = factory.OrderTrustAsksFirst
		orders = append(orders, order)
	}
	var grant *acl.Grant
	if visibility == acl.Org {
		grant = orgDefaultGrant(v.acc.rules(), Ref{Kind: ItemWorkstream, ID: ws.ID}, now)
	}
	return ws, orders, grant, nil
}
