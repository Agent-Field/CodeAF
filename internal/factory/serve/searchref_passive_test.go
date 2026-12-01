package serve

import (
	"fmt"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestSearchReferenceReadsSkipLiveProjections(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	o.h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{}, fmt.Errorf("test forbids live job projections")
	}
	var work api.WorkHome
	o.do(t, "santosh", "GET", "/v1/searchref/work", -1, nil, 200, &work)
	if len(work.Workstreams) == 0 {
		t.Fatal("passive Work lost the visible project")
	}
	o.do(t, "santosh", "GET", "/v1/searchref/people?query=mia", -1, nil, 200, nil)
	o.do(t, "santosh", "GET", "/v1/searchref/workstreams/"+ws.ID+"/files", -1, nil, 200, nil)
}
