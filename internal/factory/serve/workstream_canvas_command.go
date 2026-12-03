package serve

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/session"
)

// ── A PERSON'S AFI, DRAWING IN THE ORGANIZATION ───────────────────────────
//
// Afi in an organization window runs on the person's laptop, and its
// `canvas` command writes to the laptop. Afi there made "Jim's birthday
// invite" on Ann's Mac while the window showed Northwind Studio, so the tab
// said the canvas was gone and nobody else could ever see it (owner's video,
// 2026-11-26). This route runs one `canvas` command line in a workstream for
// the signed-in person, through the very door the server's own agent draws
// with (workstream_agent_canvas.go): only this workstream's canvases, the
// person's view to read and edit to change, a new canvas made in the
// workstream's Files as Afi's, and nothing on the server's disk. The desk
// hands it Afi's call (the org_canvas tool) from the window it was asked in.
//
// A person's own space keeps canvases too: "make a canvas in my space" is
// the request that started this.

func (h *Handler) workstreamCanvasCommandRoutes() {
	if h.config.Store == nil || h.config.Canvas == nil {
		return
	}
	h.route("/v1/workstreams/{id}/canvas/command", map[string]http.HandlerFunc{http.MethodPost: h.postCanvasCommand})
}

func (h *Handler) postCanvasCommand(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	// The door below acts with the asker's whole access as Afi. A bot, or any
	// other agent call, carries a narrowing of its own (its scope, its only
	// verbs) that the door would drop, so it is refused here as it is on the
	// bot route list.
	if _, agent := agentCallOf(r); agent {
		h.fail(w, http.StatusForbidden, botRouteRefused)
		return
	}
	asker := h.orgActor(r)
	if asker == "" {
		h.fail(w, http.StatusForbidden, "drawing a canvas needs a signed-in person")
		return
	}
	var body api.CanvasCommand
	if !h.readCanvasBody(w, r, canvasCallMost+(64<<10), &body) {
		return
	}
	size := len(body.Input)
	for _, text := range body.Files {
		size += len(text)
	}
	if size > canvasCallMost {
		h.fail(w, http.StatusRequestEntityTooLarge, "a canvas command carries at most 2 MB of input and files together")
		return
	}
	args := body.Args
	if len(args) > 0 && args[0] == "canvas" {
		args = args[1:]
	}
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		h.fail(w, http.StatusUnprocessableEntity, "args are the words after canvas, such as list or new --title \"Launch cards\"")
		return
	}
	door := &agentDoor{h: h, id: ws.ID, asker: asker, operator: v.Operator, space: ws.Space}
	out, err := door.Canvas(r.Context(), session.CanvasCall{Args: args, Input: body.Input, Files: body.Files})
	if err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	h.write(w, http.StatusOK, api.CanvasCommandAnswer{Output: out})
}

// canvasCallMost is the most one command may carry, as session's ws_canvas.
const canvasCallMost = 2 << 20
