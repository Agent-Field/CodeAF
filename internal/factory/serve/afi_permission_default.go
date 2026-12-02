package serve

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// afiDefaultWS keys a person's Afi permission for every project at once in
// the per-project settings table. No workstream id can be it.
const afiDefaultWS = "*"

// afiPermissionAction says whether action is one an Afi permission governs.
func afiPermissionAction(action string) bool {
	switch action {
	case afiTaskEdits, afiSpend, afiAskAnswers, afiMailDraft, afiMailFile, afiMailSend:
		return true
	}
	return false
}

// afiPermissionDefault reads or sets a person's own Afi permission for one
// action in every project that has no choice of its own. It is that person's
// alone and binds only their Afi. It cannot widen anything: a project with no
// choice already allows ("do_it", the default), every project's effective
// permission is still decided by the person's own rights there, and a
// project's own choice always wins.
func (h *Handler) afiPermissionDefault(w http.ResponseWriter, r *http.Request) {
	v, ok := h.afiViewer(w, r)
	if !ok {
		return
	}
	action := r.PathValue("action")
	if !afiPermissionAction(action) {
		h.fail(w, http.StatusNotFound, "This Afi action has no policy on this server")
		return
	}
	out := api.AfiPermissionDefault{Mode: "do_it"}
	rev, err := h.config.Store.AfiSetting(afiDefaultWS, v.Handle, action, &out)
	if h.failed(w, err) {
		return
	}
	out.Rev = rev
	if r.Method == http.MethodPut {
		want, ok := h.ifMatch(w, r)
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
		out = api.AfiPermissionDefault{Mode: body.Mode, Rev: want + 1, AuditID: h.newTaskID("ap_")()}
		if !h.afiSettingSaved(w, h.config.Store.SetAfiSetting(afiDefaultWS, v.Handle, action, want, out, out.AuditID)) {
			return
		}
	}
	h.write(w, http.StatusOK, out)
}
