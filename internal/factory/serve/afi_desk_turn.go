package serve

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A DESK'S AFI TURN, KEPT AS THE SERVER AGENT'S TURNS ARE ────────────────
//
// The desk's Afi makes tasks, files and automations through the person's own
// token, saying so with words_by (or made_by) "afi". When it also names its
// turn (afi_turn, desk_…), the write keeps the same receipt the server's own
// agent keeps: under the person, no chat, and that turn, with the same undo
// window. afi.turn.effects and afi.turn.undo then answer it through the same
// handlers, so every rule of an undo (only the turn's own creations, within
// the window, at the creation revision, each kind by its own conditions)
// holds unchanged. A receipt is private to the person who made it.

// errDeskAfiTurn is the refusal of a desk turn the write cannot keep.
const errDeskAfiTurn = "afi_turn names a desk Afi turn (desk_ and up to 120 of A-Z a-z 0-9 . _ -) and is sent only with Afi's words"

// deskAfiTurn is the desk turn a person's write keeps a receipt under, ""
// for none. afi says the write claims Afi's words. A call by the server's
// own agent keeps its own turn and never reads a desk's. A turn sent without
// Afi's words, or not named desk_…, is refused with 422.
func (h *Handler) deskAfiTurn(w http.ResponseWriter, r *http.Request, turn string, afi bool) (string, bool) {
	if turn == "" {
		return "", true
	}
	if _, agent := agentCallOf(r); agent {
		return "", true
	}
	if !afi || !factory.DeskAfiTurnValid(turn) {
		h.fail(w, http.StatusUnprocessableEntity, errDeskAfiTurn)
		return "", false
	}
	return turn, true
}

// wordsClaimAfi is whether a write's words_by says Afi wrote its words.
func wordsClaimAfi(wordsBy string) bool {
	return strings.ToLower(strings.TrimSpace(wordsBy)) == factory.TaskByAfi
}
