package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type signedCanvasTestEngine struct {
	factoryEngine
	features []string
	writes   []api.CanvasOpsPost
}

func (e *signedCanvasTestEngine) FactoryOrgCall(_ context.Context, _ string, request OrgRequest, out any) error {
	if request.Path == "/v1/features" && request.Method == http.MethodGet {
		*out.(*api.Features) = api.Features{Features: e.features}
		return nil
	}
	if request.Path == "/v1/canvases/cv_abcdefghijkl/ops/checked" && request.Method == http.MethodPost {
		e.writes = append(e.writes, request.Body.(api.CanvasOpsPost))
		return nil
	}
	return Errorf(CodeNotFound, "unexpected request")
}

func TestOrgCanvasCheckedSignerRequiresTheServerCapability(t *testing.T) {
	e := &signedCanvasTestEngine{features: []string{api.FeatureOrgCanvasApplyChecked}}
	if !slices.Contains(withFactoryOrgCanvasFeature(Hello{}, e).Features, api.FeatureOrgCanvasApplyCheckedSigned) {
		t.Fatal("engine does not advertise signer-bound Canvas writes")
	}
	call := methods["factory.org_canvas_apply_checked"]
	ask := json.RawMessage(`{"connection":"c1","id":"cv_abcdefghijkl","base_seq":3,"expected_signer":"reviewer","ops":[{"t":"meta","key":"title","value":"A title"}]}`)
	if _, err := call.call(e, ask); err == nil || len(e.writes) != 0 {
		t.Fatalf("the older server accepted a signer-bound write: %v, writes %+v", err, e.writes)
	}
	e.features = append(e.features, api.FeatureOrgCanvasApplyCheckedSigned)
	if _, err := call.call(e, ask); err != nil {
		t.Fatal(err)
	}
	if len(e.writes) != 1 || e.writes[0].ExpectedSigner != "reviewer" || e.writes[0].BaseSeq != 3 {
		t.Fatalf("signed write missing signer or reviewed sequence: %+v", e.writes)
	}
}
