package appwire

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestOrgDesignInfoReadsForwardToFixedRoutes(t *testing.T) {
	for _, tc := range []struct {
		method, params, path, feature string
	}{
		{"factory.org_work_chat_counts", `{"connection":"c1"}`, "/v1/workstreams/chat-counts", api.FeatureWorkChatCounts},
		{"factory.org_workstream_task_activity", `{"connection":"c1","ws":"ws_1"}`, "/v1/workstreams/ws_1/tasks?activity=1", api.FeatureWorkstreamTaskActivity},
	} {
		t.Run(tc.feature, func(t *testing.T) {
			e := &orgAccessEngine{}
			if _, err := methods[tc.method].call(e, json.RawMessage(tc.params)); err != nil {
				t.Fatal(err)
			}
			want := []OrgRequest{{Method: http.MethodGet, Path: tc.path}}
			if !reflect.DeepEqual(e.got, want) {
				t.Fatalf("forwarded %+v, want %+v", e.got, want)
			}
			hello := withFactoryOrgTasksFeature(withFactoryOrgMySpaceFeature(Hello{}, e), e)
			if !slices.Contains(hello.Features, tc.feature) {
				t.Fatalf("hello did not advertise %s", tc.feature)
			}
		})
	}
}
