package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/replyrefs"
)

func TestAgentLinesListEachReadRowOnce(t *testing.T) {
	d := &agentDoor{}
	d.refs.Add([]replyrefs.Reference{{Kind: "task", ID: "t1", Title: "Ship"}, {Kind: "file", ID: "f1", Title: "Brief"}})
	first := d.newlyRead()
	if len(first) != 2 || first[0].ID != "t1" {
		t.Fatalf("first reply read %+v", first)
	}
	if again := d.newlyRead(); len(again) != 0 {
		t.Fatalf("second reply repeated %+v", again)
	}
	d.refs.Add([]replyrefs.Reference{{Kind: "task", ID: "t1", Title: "Ship it"}, {Kind: "decision", ID: "d1", Title: "Go"}})
	if next := d.newlyRead(); len(next) != 1 || next[0].ID != "d1" {
		t.Fatalf("later reply read %+v", next)
	}
}
