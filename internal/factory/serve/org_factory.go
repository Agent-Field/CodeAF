package serve

import (
	"errors"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var errOrgFactoryMoved = errors.New("the organization's factory attachment changed")

func (h *Handler) putOrgFactory(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil && h.mode() == api.FactoryTeam) || !h.requireOperator(w, r) {
		return
	}
	var body api.OrgFactoryPut
	if !h.decode(w, r, &body, false) {
		return
	}
	if err := body.Check(); err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// The address is configuration only. The organization server never dials
	// it or forwards any of its own credentials.
	clearPhase(w)
	_, err := h.config.Store.ChangeOrgProfile(func(p *store.OrgProfile) error {
		if p.FactoryRevision != *body.Revision {
			return errOrgFactoryMoved
		}
		p.FactoryURL = body.URL
		p.FactoryRevision++
		return nil
	})
	if errors.Is(err, errOrgFactoryMoved) {
		w.Header().Set(api.PhaseHeader, api.PhasePreMutation)
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	h.getOrgProfile(w, r)
}
