package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// The Writer binding answers only to someone who may edit the exact canvas;
// a viewer is refused as an edit would be, and nothing is granted.
func TestCanvasWriterBindingNeedsEditOnThatCanvas(t *testing.T) {
	o := canvasOrg(t)
	var cv map[string]any
	o.do(t, "santosh", "POST", "/v1/canvases", -1, api.CanvasNew{Title: "Deck", Shares: []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}}, 201, &cv)
	path := "/v1/canvases/" + cv["id"].(string) + "/writer"
	var out canvasWriterReply
	o.do(t, "santosh", "GET", path, -1, nil, 200, &out)
	if !out.Editable || out.Canvas != cv["id"] || out.Draft == "" {
		t.Fatalf("writer binding = %+v", out)
	}
	o.do(t, "abir", "GET", path, -1, nil, 403, nil)
	o.do(t, "mia", "GET", path, -1, nil, 404, nil)
}
