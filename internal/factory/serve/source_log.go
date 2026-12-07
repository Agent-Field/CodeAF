package serve

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// sourceLog is GET /v1/sources/{name}/log: one source's recent reads and
// write-backs and this week's counts (Sources page "Reads", "Write back" and
// "This week"). Only the operator reads it, as only the operator manages the
// organization's sources; errors in it were redacted when they were kept.
func (h *Handler) sourceLog(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) || !h.requireOperator(w, r) {
		return
	}
	name := r.PathValue("name")
	meta, err := h.config.Store.SourceMeta(name)
	if h.failed(w, err) {
		return
	}
	out := api.SourceLog{Source: name, Reads: meta.Reads, Writes: meta.Writes, Week: meta.Week(h.clock())}
	if out.Reads == nil {
		out.Reads = []store.SourceRead{}
	}
	if out.Writes == nil {
		out.Writes = []store.SourceWrite{}
	}
	h.write(w, http.StatusOK, out)
}
