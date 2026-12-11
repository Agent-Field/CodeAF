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

// ONE EXPLANATION. A worker that refused the job reports its reason on its own
// before it returns the job; the return keeps that reason as the last word and
// does not add the generic sentence after it.
func TestWorkerReturningToBacklogKeepsTheReasonItAlreadyGave(t *testing.T) {
	f := workerSetup(t)
	job := f.add(t, "sam")
	w := f.attach(t, "sam")
	pulled := f.pull(t, w)
	const reason = "Runner refused this job: sam has no GitHub access on this server."
	if err := f.st.Update(job.ID, func(it *factory.Item) error {
		it.Stream = &factory.Stream{Log: []factory.LogLine{{Tone: "fail", Text: reason}}}
		it.Failure = &factory.Failure{Detail: reason}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", "/v1/workers/leases/"+pulled.Lease.ID+"/done", w.Credential, api.WorkerDone{State: api.StateBacklog}, 200, nil)
	it, err := f.st.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if it.Stream == nil || len(it.Stream.Log) == 0 || it.Stream.Log[len(it.Stream.Log)-1].Text != reason {
		t.Fatalf("the worker's reason is not the last word: %+v", it.Stream)
	}
	for _, line := range it.Stream.Log {
		if strings.Contains(line.Text, "without completing it") {
			t.Fatalf("a second, generic explanation followed the worker's reason: %q", line.Text)
		}
	}
}
