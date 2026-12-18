package serve

import (
	"errors"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

// ── A PERSON'S MESSAGE TO A RUNNING STEP ─────────────────────────────────
//
// POST /v1/jobs/{id}/step_message {step, text, round?} is the job page's composer on a
// step. The step's chat is on the runner running it, so the factory keeps the
// message on the job ([factory.QueueStepMessage]) and the runner is handed it
// on its next beat; its report says whether the step's conversation took it.
//
// IT IS THE SAME DOOR AS A REPLY TO THE JOB'S MANAGER: the job's person, an
// editor of its workstream or the operator may send ([jobVerbNeed] steer),
// under the job's chat rule. A step that is not running now is refused
// (409): a message is never kept for a round that would read it out of place.

// StepMessageVerb is the job door a step message takes.
const StepMessageVerb = "step_message"

func (h *Handler) stepMessage(w http.ResponseWriter, r *http.Request, it factory.Item) {
	if h.failed(w, run.CheckWriteAccess(it, "chat")) {
		return
	}
	var body api.StepMessageSend
	if !h.decode(w, r, &body, false) {
		return
	}
	if !h.workerReady(w) {
		return
	}
	from, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	if from == "" {
		from = "user"
	}
	id, err := h.workers.desk.StepMessage(it.ID, from, body.Step, body.Text, body.Round)
	if errors.Is(err, factory.ErrStepNotRunning) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	h.write(w, http.StatusOK, api.StepMessageSent{Factory: h.factory, Job: it.ID, Step: body.Step, ID: id})
}

// stepMessagesFor is every message sent to job it's step, oldest first.
func stepMessagesFor(it factory.Item, step string) []factory.StepMessage {
	var out []factory.StepMessage
	for _, m := range it.StepMessages {
		if m.Step == step {
			out = append(out, m)
		}
	}
	return out
}
