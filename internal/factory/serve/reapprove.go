package serve

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// ReapproveVerb is the owner's door for a step the job landed with an
// acceptance kept before codeaf recorded who accepted ([factory.ReapproveStep]).
const ReapproveVerb = "reapprove"

// reapprove writes the owner's acceptance on the step as it stands. ONLY THE
// OWNER: the job's main agent, or anyone acting for it, is refused, since the
// record it writes is what tells the owner's acceptance from the manager's.
func (h *Handler) reapprove(w http.ResponseWriter, r *http.Request, it factory.Item) {
	if _, agent := agentCallOf(r); agent || isBotCall(r) {
		h.fail(w, http.StatusForbidden, "only the job's owner can approve an acceptance again")
		return
	}
	var body struct {
		Step   string      `json:"step"`
		Expect *api.Expect `json:"expect,omitempty"`
	}
	if !h.decode(w, r, &body, false) || !h.fresh(w, r, it, ReapproveVerb, body.Expect) {
		return
	}
	step := strings.TrimSpace(body.Step)
	who, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	change := func(cur *factory.Item) error { return factory.ReapproveStep(cur, step, who) }
	err = h.recordAction(r, it, record.StepReapproved, step, func() error {
		if body.Expect != nil && body.Expect.Version != nil {
			return h.config.Store.UpdateExpected(it.ID, *body.Expect.Version, change)
		}
		return h.config.Store.Update(it.ID, change)
	})
	if errors.Is(err, factory.ErrReapprovalNotOwner) {
		h.fail(w, http.StatusForbidden, err.Error())
		return
	}
	if errors.Is(err, factory.ErrNoReapproval) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	h.finish(w, err)
}
