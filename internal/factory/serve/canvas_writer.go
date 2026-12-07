package serve

import (
	"net/http"
	"sort"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

//	GET /v1/canvases/{id}/writer   whoever may edit the canvas
//
// The organization Writer binding for a Doc: proof that the caller may edit
// this exact canvas (anyone else gets 403 or 404 exactly as an edit would),
// the organization's Writer agent if the roster has one, and an unsent
// draft for the caller's composer. Nothing is granted or sent. The Writer
// edits only through the caller's own chat, with the caller's own edit
// right.

type canvasWriterReply struct {
	Canvas   string        `json:"canvas"`
	Editable bool          `json:"editable"`
	Writer   *canvasWriter `json:"writer,omitempty"`
	Draft    string        `json:"draft"`
}

type canvasWriter struct {
	Agent string `json:"agent"`
	Name  string `json:"name"`
}

func (h *Handler) canvasWriterRoutes() {
	h.route("/v1/canvases/{id}/writer", map[string]http.HandlerFunc{http.MethodGet: h.canvasWriter})
}

func (h *Handler) canvasWriter(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.findCanvas(w, r, factory.RoleEdit)
	if !ok {
		return
	}
	out := canvasWriterReply{Canvas: c.ID, Editable: true, Draft: "Help me write and tighten this Doc."}
	agents, err := h.config.Store.OrgAgents()
	if h.failed(w, err) {
		return
	}
	ids := make([]string, 0, len(agents))
	for id := range agents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		a := agents[id]
		if a.Roster == factory.AgentRosterOrg && strings.EqualFold(strings.TrimSpace(a.Name), "writer") {
			out.Writer = &canvasWriter{Agent: id, Name: a.Name}
			break
		}
	}
	h.write(w, http.StatusOK, out)
}
