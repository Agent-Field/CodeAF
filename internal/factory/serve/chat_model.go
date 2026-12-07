package serve

// chatModel is the model a person's chat was made on ("" for Afi's
// conversation and for a chat made without one), after the server's pin
// ([Handler.textModel]). The runner still checks it against the server's
// model route rules and prices it before any spend.
func (h *Handler) chatModel(seat agentSeat) string {
	if seat.chat == "" {
		return ""
	}
	meta, ok := readChatMeta(h.chatDir(seat.ws, seat.person, seat.chat))
	if !ok || meta.Model == "" {
		return ""
	}
	return h.textModel(meta.Model)
}
