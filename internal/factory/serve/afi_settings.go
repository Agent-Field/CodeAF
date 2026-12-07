package serve

import (
	"errors"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

const afiTaskEdits = "task_edits"
const afiSpend = "spend"
const afiAskAnswers = "ask_answers"
const afiMailDraft = "mail_draft"
const afiMailFile = "mail_file"
const afiMailSend = "mail_send"

var errAfiSpendNever = errors.New("Afi's spending permission is Never")
var errAfiSpendAsk = errors.New("Afi needs an approved estimate before spending")

const afiPreferences = "preferences"

func (h *Handler) afiSettingsViewer(w http.ResponseWriter, r *http.Request) (string, wsViewer, bool) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return "", v, false
	}
	if _, isAgent := agentCallOf(r); v.Handle == "" || v.Agent != nil || isAgent {
		h.fail(w, http.StatusForbidden, "Afi settings need a signed-in person")
		return "", v, false
	}
	return ws.ID, v, true
}

func (h *Handler) afiSettingSaved(w http.ResponseWriter, err error) bool {
	if errors.Is(err, store.ErrAfiSettingStale) {
		h.fail(w, http.StatusPreconditionFailed, err.Error())
		return false
	}
	return !h.failed(w, err)
}

func (h *Handler) readAfiPermission(ws, viewer, action string) (api.AfiPermission, error) {
	p := api.AfiPermission{Mode: "do_it"}
	rev, err := h.config.Store.AfiSetting(ws, viewer, action, &p)
	p.Rev = rev
	if err != nil || rev > 0 {
		return p, err
	}
	// A project without its own choice follows the person's default for
	// every project (afi_permission_default.go); its revision stays the
	// project's own, so a first save there still sends zero.
	var def api.AfiPermissionDefault
	defRev, err := h.config.Store.AfiSetting(afiDefaultWS, viewer, action, &def)
	if err == nil && defRev > 0 {
		p.Mode, p.Inherited = def.Mode, true
	}
	return p, err
}

func (h *Handler) afiPermission(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.afiSettingsViewer(w, r)
	if !ok {
		return
	}
	action := r.PathValue("action")
	if !afiPermissionAction(action) {
		h.fail(w, http.StatusNotFound, "This Afi action has no policy on this server")
		return
	}
	p, err := h.readAfiPermission(ws, v.Handle, action)
	if h.failed(w, err) {
		return
	}
	if r.Method == http.MethodPut {
		rev, ok := h.ifMatch(w, r)
		if !ok {
			return
		}
		var body api.AfiPermissionSet
		if !h.decode(w, r, &body, false) {
			return
		}
		switch body.Mode {
		case "ask", "do_it", "never":
		default:
			h.fail(w, http.StatusUnprocessableEntity, "mode must be ask, do_it or never")
			return
		}
		p = api.AfiPermission{Mode: body.Mode, Rev: rev + 1, AuditID: h.newTaskID("ap_")()}
		if !h.afiSettingSaved(w, h.config.Store.SetAfiSetting(ws, v.Handle, action, rev, p, p.AuditID)) {
			return
		}
	}
	space, found, err := h.config.Store.Workstream(ws)
	if h.failed(w, err) {
		return
	}
	p.Effective = p.Mode == "do_it" && found && v.canWrite(space) && space.ArchivedAt == nil
	switch action {
	case afiMailDraft, afiMailFile, afiMailSend:
		p.Effective = false
	case afiTaskEdits, afiAskAnswers:
		p.Effective = p.Effective && !space.Space
	case afiSpend:
		cap := dailyFollowSummaryUSD
		if space.BudgetUSD != nil {
			cap = min(cap, *space.BudgetUSD)
		}
		if space.MonthlyLimitUSD != nil {
			cap = min(cap, *space.MonthlyLimitUSD)
		}
		if h.spacesServed() {
			settings, err := h.config.Store.MySpaceSettings()
			if h.failed(w, err) {
				return
			}
			if settings.OrgLimitUSD != nil {
				cap = min(cap, *settings.OrgLimitUSD)
			}
		}
		if p.Mode == "never" || !found || !v.canWrite(space) || space.ArchivedAt != nil {
			cap = 0
		}
		p.EffectiveSpendCapUSD = &cap
	}
	h.write(w, http.StatusOK, p)
}

func (h *Handler) readAfiPreferences(ws, viewer string) (api.AfiPreferences, error) {
	p, err := h.readAfiPreferenceState(ws, viewer)
	return api.AfiPreferences{AfiPreferencesSet: p.AfiPreferencesSet, Rev: p.Rev}, err
}

func (h *Handler) afiPreference(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.afiSettingsViewer(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		p, err := h.readAfiPreferences(ws, v.Handle)
		if !h.failed(w, err) {
			h.write(w, http.StatusOK, p)
		}
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body api.AfiPreferencesSet
	if !h.decode(w, r, &body, false) {
		return
	}
	switch body.Tone {
	case "", "direct", "warm":
	default:
		h.fail(w, http.StatusUnprocessableEntity, "tone must be direct or warm")
		return
	}
	switch body.BriefLength {
	case "", "short", "standard", "detailed":
	default:
		h.fail(w, http.StatusUnprocessableEntity, "brief_length must be short, standard or detailed")
		return
	}
	if !factory.ModelID(body.PlanningModel) {
		h.fail(w, http.StatusUnprocessableEntity, "Invalid planning model")
		return
	}
	switch body.TrustDefault {
	case "", "asks_first", "earning":
	default:
		h.fail(w, http.StatusUnprocessableEntity, "The initial trust must be asks_first or earning")
		return
	}
	if body.PromotionRuns < 0 || body.PromotionRuns > 100 || body.PauseSeconds < 0 ||
		body.PauseSeconds > 3600 || body.RetentionDays < 0 || body.RetentionDays > 3650 ||
		body.PauseAfterRuns < 0 || body.PauseAfterRuns > afiOrderPauseRunsMost {
		h.fail(w, http.StatusUnprocessableEntity, "Invalid promotion, pause or retention limit")
		return
	}
	if h.afiSettingSaved(w, h.saveAfiPreferences(ws, v.Handle, rev, body)) {
		h.write(w, http.StatusOK, api.AfiPreferences{AfiPreferencesSet: body, Rev: rev + 1})
	}
}

func (h *Handler) checkAfiSpend(ws, who string, quoted bool) error {
	p, err := h.readAfiPermission(ws, who, afiSpend)
	if err != nil {
		return err
	}
	switch {
	case p.Mode == "never":
		return errAfiSpendNever
	case p.Mode == "ask" && !quoted:
		return errAfiSpendAsk
	}
	return nil
}

func (h *Handler) afiSpendPolicyRefused(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, errAfiSpendNever):
		h.fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errAfiSpendAsk):
		h.fail(w, http.StatusConflict, err.Error())
	default:
		return false
	}
	return true
}
