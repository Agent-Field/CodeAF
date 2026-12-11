package appwire

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestCheckedCanvasWireRequiresExplicitRevision(t *testing.T) {
	const params = `"connection":"c","id":"cv_fixture00000","ops":[{"t":"meta","key":"title","value":"Reviewed"}]`
	for _, prefix := range []string{"", `"base_seq":null,`, `"base_seq":-1,`} {
		engine := &orgTaskActionEngine{}
		_, err := methods["factory.org_canvas_apply_checked"].call(engine, json.RawMessage("{"+prefix+params+"}"))
		if err == nil || engine.request.Path != "" {
			t.Fatalf("checked Canvas accepted invalid revision %q", prefix)
		}
	}
	for _, tc := range []struct{ method, prefix, route string }{
		{"factory.org_canvas_apply", "", "/ops"},
		{"factory.org_canvas_apply_checked", `"base_seq":0,`, "/ops/checked"},
	} {
		engine := &orgTaskActionEngine{}
		_, err := methods[tc.method].call(engine, json.RawMessage("{"+tc.prefix+params+"}"))
		if err != nil {
			t.Fatal(err)
		}
		request := engine.request
		body, ok := request.Body.(api.CanvasOpsPost)
		if request.Method != http.MethodPost || request.Path != "/v1/canvases/cv_fixture00000"+tc.route || !ok || body.BaseSeq != 0 {
			t.Fatalf("%s did not forward revision zero: %+v", tc.method, request)
		}
	}
}
