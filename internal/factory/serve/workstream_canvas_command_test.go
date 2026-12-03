package serve

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A PERSON'S AFI DRAWS IN THE ORGANIZATION (owner's video, 2026-11-26: Afi in
// an organization window made a canvas on the laptop, which nobody else could
// open). One `canvas` command per request, in a workstream, as the person:
// "make a canvas in my space" lands in their space's Files on the server, it
// can be drawn on again and again, and the people it is shared with read it
// while nobody else reaches it.
func TestPersonsAfiDrawsACanvasInTheOrganization(t *testing.T) {
	o := canvasOrg(t)
	o.h.workstreamCanvasCommandRoutes()
	run := func(who, ws string, status int, args ...string) string {
		t.Helper()
		var out api.CanvasCommandAnswer
		o.do(t, who, "POST", "/v1/workstreams/"+ws+"/canvas/command", -1, api.CanvasCommand{Args: args}, status, &out)
		return out.Output
	}

	var space api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &space)
	var made struct{ ID string }
	if err := json.Unmarshal([]byte(run("santosh", space.Workstream.ID, 200, "canvas", "new", "--title", "Jim's birthday invite")), &made); err != nil || made.ID == "" {
		t.Fatalf("new answered nothing usable: %v", err)
	}
	c, ok, err := o.st.Canvas(made.ID)
	if err != nil || !ok || c.Workstream != space.Workstream.ID {
		t.Fatalf("the canvas = %+v %v %v, want it in santosh's space", c, ok, err)
	}
	// Drawn on twice: each request is a fresh door, and the agent is seated once.
	run("santosh", space.Workstream.ID, 200, "frame", "add", made.ID, "--kind", "design", "--name", "Invite", "--json", `{"w":1080,"h":1350}`)
	run("santosh", space.Workstream.ID, 200, "frame", "add", made.ID, "--kind", "design", "--name", "Back", "--json", `{"w":1080,"h":1350}`)
	if shown := run("santosh", space.Workstream.ID, 200, "show", made.ID); !strings.Contains(shown, "Invite") || !strings.Contains(shown, "Back") {
		t.Fatalf("show = %.300s", shown)
	}
	if list := run("santosh", space.Workstream.ID, 200, "list"); !strings.Contains(list, made.ID) {
		t.Fatalf("list = %.300s", list)
	}
	files, err := o.h.config.Store.WorkstreamFiles(space.Workstream.ID)
	if err != nil {
		t.Fatal(err)
	}
	named := false
	for _, f := range files {
		named = named || (f.CanvasID == made.ID && f.Kind == factory.FileCanvas)
	}
	if !named {
		t.Fatal("the canvas is not in the space's Files")
	}

	// Someone else's space is not reachable, and a workstream shared to view reads but does not draw.
	run("abir", space.Workstream.ID, 404)
	pantry := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+pantry.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	var cards struct{ ID string }
	_ = json.Unmarshal([]byte(run("santosh", pantry.ID, 200, "new", "--title", "Launch cards")), &cards)
	run("abir", pantry.ID, 200, "show", cards.ID)
	run("abir", pantry.ID, 422, "frame", "add", cards.ID, "--kind", "design", "--name", "Mine")
	run("abir", pantry.ID, 422, "new", "--title", "Abir's")
	// A canvas of another workstream is not this one's.
	run("santosh", pantry.ID, 422, "show", made.ID)
	// A flag that reaches the server's disk is refused.
	run("santosh", pantry.ID, 422, "show", cards.ID, "--root", "/")
}
