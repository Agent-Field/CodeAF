package serve

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A STEP'S CONVERSATION, KEPT WHERE THE JOB IS ──────────────────────────
//
// A step's chat is a file on the runner that ran it, so an organization's
// factory had only its manager's thread. A worker the factory admits
// (api.Job.StepConversations) sends each finished round's conversation in its
// report; the factory keeps it by job, step and round in its own store, never
// on the job, so a job's read stays the size it was. Only the lease holder's
// report reaches here (the report door checks the lease first), and only a
// step the job has, in a round it ran, is kept. Reading them back keeps the
// job read's rule on who may see a job.

// checkStepConversations refuses a report whose step conversations a factory
// could not keep as sent: too many for one report, or one naming no step or
// round, or carrying a line of an unknown kind or past the bounds.
func checkStepConversations(cs []factory.StepConversation) error {
	if len(cs) > factory.StepConversationsPerReport {
		return fmt.Errorf("a report carries at most %d step conversations", factory.StepConversationsPerReport)
	}
	for _, c := range cs {
		if !factory.ValidStepConversation(c) {
			return fmt.Errorf("step conversation %q round %d names a step and a round of known lines within bounds", c.Step, c.Round)
		}
	}
	return nil
}

// ranStepRounds is the step conversations whose step the job has and whose
// round that step has reached; a runner that reshaped its steps since may name
// one the job no longer has, which is left out rather than kept under a step
// nobody can read.
func ranStepRounds(it factory.Item, cs []factory.StepConversation) []factory.StepConversation {
	var out []factory.StepConversation
	for _, c := range cs {
		for _, ph := range factory.AllPhases(it) {
			if ph.Name == c.Step && c.Round <= max(ph.Round, lastRound(ph.Rounds)) {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

func lastRound(rounds []factory.RoundLine) int {
	most := 0
	for _, r := range rounds {
		most = max(most, r.Round)
	}
	return most
}

// keepStepConversations keeps each of cs for job id. A conversation that
// could not be written is said on the job's activity, never dropped silently.
func (h *Handler) keepStepConversations(id int, cs []factory.StepConversation) {
	if h.config.Store == nil {
		return
	}
	for _, c := range cs {
		if err := h.config.Store.PutStepConversation(id, c); err != nil {
			h.noteKept(id, fmt.Sprintf("the %s step's round %d conversation could not be kept: %s", c.Step, c.Round, err))
		}
	}
}

// stepConversation is GET /v1/jobs/{id}/steps/{step}/conversation: one page
// of one kept round of the step's conversation. IT IS THE JOB'S OWN READ
// ([Handler.findJob]): a caller who may not see the job is told it does not
// exist, as its thread is. round picks a kept round (the newest when absent)
// and cursor the first line of the page.
func (h *Handler) stepConversation(w http.ResponseWriter, r *http.Request) {
	it, ok := h.findJob(w, r)
	if !ok {
		return
	}
	step := r.PathValue("step")
	round, err := queryCount(r, "round")
	if err != nil {
		h.fail(w, http.StatusBadRequest, "round is a round's number")
		return
	}
	cursor, err := queryCount(r, "cursor")
	if err != nil {
		h.fail(w, http.StatusBadRequest, "cursor is the next value a page answered")
		return
	}
	if h.config.Store == nil || strings.TrimSpace(step) == "" {
		h.fail(w, http.StatusNotFound, "no conversation was kept for this step")
		return
	}
	rounds, err := h.config.Store.StepConversationRounds(it.ID, step)
	if h.failed(w, err) {
		return
	}
	messages := stepMessagesFor(it, step)
	if len(rounds) == 0 && (len(messages) == 0 || round != 0) {
		h.fail(w, http.StatusNotFound, "no conversation was kept for this step")
		return
	}
	if len(rounds) == 0 {
		// A step running its first round has nothing kept yet, but the
		// messages a person sent it are read here with whether it heard them.
		h.write(w, http.StatusOK, api.StepConversationPage{Factory: h.factory, Job: it.ID, Step: step, Rounds: []int{}, Entries: []factory.StepEntry{}, Messages: messages})
		return
	}
	if round == 0 {
		round = rounds[len(rounds)-1]
	}
	c, found, err := h.config.Store.StepConversation(it.ID, step, round)
	if h.failed(w, err) {
		return
	}
	if !found {
		h.fail(w, http.StatusNotFound, "no conversation was kept for this round")
		return
	}
	page := api.StepConversationPage{Factory: h.factory, Job: it.ID, Step: step, Round: round, Rounds: rounds, Cut: c.Cut, Cursor: cursor, Entries: []factory.StepEntry{}, Messages: messages}
	if cursor < len(c.Entries) {
		end := min(len(c.Entries), cursor+api.StepConversationPageMost)
		page.Entries = append(page.Entries, c.Entries[cursor:end]...)
		if end < len(c.Entries) {
			page.Next = end
		}
	}
	h.write(w, http.StatusOK, page)
}

// queryCount is a non-negative whole number in r's query, zero when absent.
func queryCount(r *http.Request, name string) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s is a whole number", name)
	}
	return n, nil
}
