package serve_test

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestWorkerReturningToBacklogAlwaysExplainsWhy(t *testing.T) {
	for _, reported := range []bool{false, true} {
		t.Run(map[bool]string{false: "no_round", true: "failed_rounds"}[reported], func(t *testing.T) {
			f := workerSetup(t)
			job := f.add(t, "sam")
			w := f.attach(t, "sam")
			pulled := f.pull(t, w)
			endpoint := "/v1/workers/leases/" + pulled.Lease.ID
			if reported {
				if err := f.st.Update(job.ID, func(it *factory.Item) error {
					it.Stream = &factory.Stream{Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseFailed, Round: 2}}}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			f.request(t, "POST", endpoint+"/done", w.Credential, api.WorkerDone{State: api.StateBacklog}, 200, nil)
			it, err := f.st.Get(job.ID)
			if err != nil {
				t.Fatal(err)
			}
			var words string
			if it.Stream != nil {
				for _, line := range it.Stream.Log {
					words += line.Text
				}
			}
			if !strings.Contains(words, "Runner returned this job to Backlog without completing it") {
				t.Fatalf("silent return: state=%s stream=%+v", it.State, it.Stream)
			}
		})
	}
}
