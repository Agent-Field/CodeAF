package appwire

import (
	"encoding/json"
	"net/http"
	"testing"
)

// A Library page is filed under a collection and a topic: add and set carry
// the folder to the organization's server as sent, and set can file a page
// nowhere with an empty folder.
func TestOrgLibraryAddAndSetForwardTheFolder(t *testing.T) {
	tests := []struct {
		method, params, verb, path, body string
	}{
		{"factory.org_library_add", `{"connection":"c","title":"Refunds","body":"How","folder":["Billing","Refunds"]}`, http.MethodPost, "/v1/library", `{"body":"How","folder":["Billing","Refunds"],"title":"Refunds"}`},
		{"factory.org_library_add", `{"connection":"c","title":"Refunds","body":"How"}`, http.MethodPost, "/v1/library", `{"body":"How","title":"Refunds"}`},
		{"factory.org_library_set", `{"connection":"c","page":"lib_1","folder":["Billing"]}`, http.MethodPatch, "/v1/library/lib_1", `{"folder":["Billing"]}`},
		{"factory.org_library_set", `{"connection":"c","page":"lib_1","folder":[]}`, http.MethodPatch, "/v1/library/lib_1", `{"folder":[]}`},
		{"factory.org_library_set", `{"connection":"c","page":"lib_1","title":"T"}`, http.MethodPatch, "/v1/library/lib_1", `{"title":"T"}`},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.params, func(t *testing.T) {
			e := &orgTaskActionEngine{}
			if _, err := methods[tc.method].call(e, json.RawMessage(tc.params)); err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(e.request.Body)
			if err != nil {
				t.Fatal(err)
			}
			if e.request.Method != tc.verb || e.request.Path != tc.path || string(body) != tc.body {
				t.Fatalf("request %+v body %s, want %s", e.request, body, tc.body)
			}
		})
	}
}

// The recent questions read forwards where today is counted and which page.
func TestOrgLibraryQuestionsForwardPaging(t *testing.T) {
	e := &orgTaskActionEngine{}
	params := `{"connection":"c","query":"deploy","timezone":"Asia/Kolkata","before":"2026-12-01T09:00:00Z lq_1","limit":20}`
	if _, err := methods[FeatureOrgLibraryQuestions].call(e, json.RawMessage(params)); err != nil {
		t.Fatal(err)
	}
	want := "/v1/library/questions?before=2026-12-01T09%3A00%3A00Z+lq_1&limit=20&query=deploy&timezone=Asia%2FKolkata"
	if e.request.Method != http.MethodGet || e.request.Path != want {
		t.Fatalf("request %+v, want GET %s", e.request, want)
	}
}
