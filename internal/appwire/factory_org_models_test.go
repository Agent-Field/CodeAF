package appwire

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestOrgModelsWireMethodAndFeatureWord(t *testing.T) {
	e := &orgAccessEngine{}
	m, ok := methods["factory.org_models"]
	if !ok {
		t.Fatal("methods[factory.org_models] is not registered")
	}
	out, err := m.call(e, json.RawMessage(`{"connection":"c1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(e.got) != 1 || e.got[0].Method != http.MethodGet || e.got[0].Path != "/v1/org/models" {
		t.Fatalf("requests %+v", e.got)
	}
	got, ok := out.(*api.OrgModels)
	if !ok {
		t.Fatalf("result type = %T, want *api.OrgModels", out)
	}
	if got.Models == nil {
		t.Fatal("models is nil, want []")
	}

	orgHello := withFactoryOrgFeature(Hello{}, e)
	if !slices.Contains(orgHello.Features, "org_models") {
		t.Fatalf("org engine hello missing org_models: %v", orgHello.Features)
	}
	for _, plain := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		if h := withFactoryOrgFeature(Hello{}, plain); slices.Contains(h.Features, "org_models") {
			t.Fatalf("%T announced org_models: %v", plain, h.Features)
		}
	}
}
