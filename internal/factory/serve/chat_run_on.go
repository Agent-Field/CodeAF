package serve

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A CHAT RUN ON ITS PERSON'S OWN COMPUTER ────────────────────────────────
//
// A person's chat runs on this server unless, making it, they name one of
// their OWN registered runners (run_on "runner:<id>", hello
// org_chat_run_on). Then it runs there, on their engine with their model key,
// the way a driver's laptop runs Afi's pane (factory.AgentRunnerDriver), and
// what it spends is posted to the workstream in their name. The rules stay:
//
//   - ONLY THEIR OWN COMPUTER. The runner must be one runnerList answers the
//     caller, which never holds anyone else's machine (operator included).
//   - NEVER PAST A READ SCOPE. A project whose agent read scope restricts its
//     sources keeps its chats here, where the scope is enforced, exactly as
//     it refuses a driver's hand.
//   - NOTHING HERE CHANGES ITS SPEND OR VISIBILITY: the chat row, its
//     sharing and the workstream's budget and space limit are the same.

var (
	errChatRunOnBad   = errors.New(`run_on is "server" or "runner:<id>" naming one of your own computers`)
	errChatRunOnNotMe = errors.New("that computer is not one of yours; register it from its own desk first")
	errChatRunOnScope = errors.New("Project agent read scopes require server-run agents.")
	// errAgentRunsElsewhere stops any turn in a chat run on its computer.
	errAgentRunsElsewhere = errors.New(chatRunsElsewhereWords)
)

// chatRunsElsewhereWords is why this server will not answer a chat that runs
// on its person's computer.
const chatRunsElsewhereWords = "This chat runs on your computer. Open it there to talk to it."

// chatRunsOn is the "runner:<id>" seat's chat runs on, "" when it runs here
// (or is Afi's conversation). THIS SERVER NEVER ANSWERS A CHAT THAT RUNS
// THERE (agentCannot): no turn, no quote, no spend on the organization's key.
func (h *Handler) chatRunsOn(seat agentSeat) string {
	if seat.chat == "" || seat.person == "" {
		return ""
	}
	meta, ok := readChatMeta(h.chatDir(seat.ws, seat.person, seat.chat))
	if !ok {
		return ""
	}
	return meta.RunOn
}

// chatRunOnMost is the longest runner id run_on may name.
const chatRunOnMost = 200

// chatRunOn checks a create's run_on: "" for the server, else the kept
// "runner:<id>".
func (h *Handler) chatRunOn(r *http.Request, ws factory.OrgWorkstream, person, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == api.ChatRunOnServer {
		return "", nil
	}
	id, ok := strings.CutPrefix(raw, api.ChatRunOnRunnerPrefix)
	if !ok || id == "" || len(id) > chatRunOnMost || strings.ContainsFunc(id, func(c rune) bool { return c <= ' ' || c == 0x7f }) {
		return "", errChatRunOnBad
	}
	scopes, err := h.projectReadScopes(ws.ID)
	if err != nil {
		return "", err
	}
	if len(scopes) != 0 {
		return "", errChatRunOnScope
	}
	runners, err := h.runnerList(r, person)
	if err != nil {
		return "", err
	}
	for _, row := range runners {
		if row.ID == id && factory.NormalizeHandle(row.Owner) == factory.NormalizeHandle(person) {
			return api.ChatRunOnRunnerPrefix + id, nil
		}
	}
	return "", errChatRunOnNotMe
}

// chatRunOnStatus is the status a refused run_on answers.
func chatRunOnStatus(err error) int {
	switch {
	case errors.Is(err, errChatRunOnBad), errors.Is(err, errChatRunOnNotMe):
		return http.StatusUnprocessableEntity
	case errors.Is(err, errChatRunOnScope), errors.Is(err, errProjectSourceRead):
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}
