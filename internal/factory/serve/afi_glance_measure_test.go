package serve

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// TestMeasureAfiGlance times the glance over many workstreams and jobs. It runs
// only with CODEAF_MEASURE_GLANCE=1 and reports the time per read.
func TestMeasureAfiGlance(t *testing.T) {
	if os.Getenv("CODEAF_MEASURE_GLANCE") != "1" {
		t.Skip("set CODEAF_MEASURE_GLANCE=1 to measure")
	}
	o := newWSOrg(t)
	const workstreams, jobsEach, reads = 30, 40, 20
	for w := range workstreams {
		ws := o.create(t, "santosh", api.WorkstreamNew{Name: fmt.Sprintf("Project %d", w)}).ID
		for j := range jobsEach {
			if _, err := o.st.Create(factory.Item{Title: fmt.Sprintf("job %d", j), Repo: "acme/api", PolicyGroup: ws, Kind: factory.KindIssue, State: factory.StateQueued}); err != nil {
				t.Fatal(err)
			}
		}
	}
	var g api.AfiGlance
	o.do(t, "santosh", "GET", "/v1/afi/glance?timezone=UTC", -1, nil, 200, &g)
	start := time.Now()
	for range reads {
		o.do(t, "santosh", "GET", "/v1/afi/glance?timezone=UTC", -1, nil, 200, &g)
	}
	t.Logf("glance over %d workstreams × %d jobs: %v per read (up_next %d)", workstreams, jobsEach, time.Since(start)/reads, g.Counts.UpNext)
}
