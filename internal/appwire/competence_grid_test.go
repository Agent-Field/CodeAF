package appwire

import (
	"encoding/json"
	"testing"
)

// gridEngine answers only competence reads; the rest of Engine is unused.
type gridEngine struct {
	Engine
	Competencer
	asked []CompetenceMapParams
}

func (g *gridEngine) CompetenceMap(p CompetenceMapParams) (CompetenceMap, error) {
	g.asked = append(g.asked, p)
	return CompetenceMap{Model: p.Model, Scope: p.Scope}, nil
}

func TestCompetenceGridReadsEachModelInOrder(t *testing.T) {
	e := &gridEngine{}
	raw, _ := json.Marshal(CompetenceGridParams{Models: []string{"a/x", "b/y"}, Scope: "repo"})
	got, err := methods[FeatureCompetenceGrid].call(e, raw)
	if err != nil {
		t.Fatal(err)
	}
	grid := got.(*CompetenceGrid)
	if len(grid.Maps) != 2 || grid.Maps[0].Model != "a/x" || grid.Maps[1].Model != "b/y" || e.asked[1].Scope != "repo" {
		t.Fatalf("grid = %+v asked = %+v", grid, e.asked)
	}
	raw, _ = json.Marshal(CompetenceGridParams{Models: []string{"a/x", "a/x"}})
	if _, err := methods[FeatureCompetenceGrid].call(e, raw); err == nil {
		t.Fatal("a repeated model was read")
	}
}
