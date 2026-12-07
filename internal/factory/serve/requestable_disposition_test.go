package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// EVERY REQUESTABLE ROW SAYS WHO A REQUEST LANDS WITH: the named receiver,
// or everyone in it when it names none.
func TestRequestableSaysWhoARequestLandsWith(t *testing.T) {
	o := newWSOrg(t)
	o.orgScene(t)
	var got api.RequestableWorkstreams
	o.do(t, "mia", "GET", "/v1/workstreams/requestable", -1, nil, 200, &got)
	if len(got.Workstreams) == 0 {
		t.Fatal("nothing is requestable")
	}
	for _, ws := range got.Workstreams {
		want := "everyone"
		if ws.Receiver != nil {
			want = "person"
		}
		if ws.Disposition != want {
			t.Fatalf("%s: disposition %q, receiver %+v", ws.Name, ws.Disposition, ws.Receiver)
		}
	}
}
