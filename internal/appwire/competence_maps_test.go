package appwire

import (
	"encoding/json"
	"slices"
	"testing"
)

type competenceMapsEngine struct {
	*fakeEngine
	scope string
}

func (e *competenceMapsEngine) CompetenceMaps(p CompetenceMapsParams) (CompetenceMaps, error) {
	e.scope = p.Scope
	return CompetenceMaps{Scope: p.Scope, Maps: []CompetenceMap{{Model: "a", Scope: p.Scope}, {Model: "b", Scope: p.Scope}}}, nil
}

func TestCompetenceMapsAnswersEveryModelUnderOneScope(t *testing.T) {
	e := &competenceMapsEngine{fakeEngine: &fakeEngine{}}
	if !slices.Contains(helloFeatures(t, e), FeatureCompetenceMaps) {
		t.Fatal("hello does not announce competence.maps")
	}
	out, err := methods[FeatureCompetenceMaps].call(e, json.RawMessage(`{"scope":"place:acme/api"}`))
	if err != nil || e.scope != "place:acme/api" {
		t.Fatalf("scope %q: %v", e.scope, err)
	}
	if got := out.(*CompetenceMaps); len(got.Maps) != 2 || got.Maps[1].Scope != "place:acme/api" {
		t.Fatalf("maps = %+v", got)
	}
}
