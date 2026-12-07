package appwire

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"
)

type activityKindEngine struct {
	factoryEngine
	kind string
}

func (e *activityKindEngine) FactoryActivityOfKind(_ context.Context, _ string, _ time.Time, _ int, kind string) (FactoryActivity, error) {
	e.kind = kind
	return FactoryActivity{}, nil
}

func TestFactoryActivityPassesItsKindFilter(t *testing.T) {
	e := &activityKindEngine{}
	if !slices.Contains(withFactoryRoutesFeature(Hello{}, e).Features, FeatureFactoryActivityKind) {
		t.Fatal("hello does not announce factory.activity_kind")
	}
	if _, err := methods["factory.activity"].call(e, json.RawMessage(`{"factory":"f","kind":"routes_changed"}`)); err != nil {
		t.Fatal(err)
	}
	if e.kind != "routes_changed" {
		t.Fatalf("kind = %q", e.kind)
	}
}
