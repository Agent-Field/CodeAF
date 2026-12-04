package serve

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A DESK'S AFI TURN, KEPT AS THE SERVER AGENT'S TURNS ARE ────────────────
//
// The desk's Afi makes tasks, files and automations through the person's own
// token, saying so with words_by (or made_by) "afi". When it also names its
// chat and turn (factory.AfiTurnRef), the write keeps the same receipt the
// server's own agent keeps: under the person, the desk chat's own key and
// that turn, with the same undo window. afi.turn.effects and afi.turn.undo
// {chat, turn} then answer it through the same handlers, so every rule of an
// undo (only the turn's own creations, within the window, at the creation
// revision, each kind by its own conditions) holds unchanged. A receipt is
// private to the person who made it.

// errDeskAfiTurn is the refusal of a desk turn the write cannot keep.
var errDeskAfiTurn = "chat and turn name a desk Afi turn (chat: up to " + strconv.Itoa(factory.DeskAfiChatMost) + " of " +
	factory.DeskAfiChatChars + ", never a server chat; turn: a whole number from 0) and are sent together, only with Afi's words"

// deskTurn is where a desk turn's receipt is kept: the chat key and turn.
type deskTurn struct{ chat, turn string }

// deskAfiTurn is the desk turn a person's write keeps a receipt under, nil
// for none. wordsAreAfi says the write claims Afi's words. A call by the
// server's own agent keeps its own turn and never reads a desk's. A turn
// sent without Afi's words, half sent, or misnamed is refused with 422.
func (h *Handler) deskAfiTurn(w http.ResponseWriter, r *http.Request, ref factory.AfiTurnRef, wordsAreAfi bool) (*deskTurn, bool) {
	if !ref.Sent() {
		return nil, true
	}
	if _, agent := agentCallOf(r); agent {
		return nil, true
	}
	if !wordsAreAfi || !ref.Valid() {
		h.fail(w, http.StatusUnprocessableEntity, errDeskAfiTurn)
		return nil, false
	}
	return &deskTurn{factory.DeskAfiChatKey(ref.Chat), strconv.FormatInt(*ref.Turn, 10)}, true
}

// turnChatOf is the chat a turn's receipts are read under: a server chat as
// chatOf reads it, or a desk's Afi chat under its own key.
func (h *Handler) turnChatOf(w http.ResponseWriter, ws factory.OrgWorkstream, person, raw string) (string, bool) {
	chat := strings.TrimSpace(raw)
	if chat != "" && person != "" && factory.DeskAfiChatValid(chat) {
		return factory.DeskAfiChatKey(chat), true
	}
	return h.chatOf(w, ws, person, raw)
}

// wordsClaimAfi is whether a write's words_by says exactly "afi". It is
// stricter than factory.WordsAuthor, which reads any unknown claim as Afi's:
// a receipt is kept only on the desk's own word.
func wordsClaimAfi(wordsBy string) bool {
	return strings.ToLower(strings.TrimSpace(wordsBy)) == factory.TaskByAfi
}
