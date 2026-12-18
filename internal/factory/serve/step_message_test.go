package serve_test

import (
	"fmt"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// A PERSON'S MESSAGE TO A RUNNING STEP GOES TO THE RUNNER HOLDING THE JOB. The
// factory takes it only for the step running now, hands it to the holding
// worker on its beat (never to another worker), and the worker's receipt
// settles it; the step's conversation read shows it with whether it was heard.
func TestStepMessageReachesTheHoldingRunnerAndSettles(t *testing.T) {
	f := workerSetup(t)
	first, second := f.attach(t, "sam"), f.attach(t, "raj")
	one, _ := f.add(t, "sam"), f.add(t, "raj")
	var p, other api.WorkerPull
	f.request(t, "GET", "/v1/workers/pull", first.Credential, nil, 200, &p)
	f.request(t, "GET", "/v1/workers/pull", second.Credential, nil, 200, &other)
	if err := f.st.Update(one.ID, func(it *factory.Item) error {
		it.Stream = &factory.Stream{Cur: 0, Phases: []factory.Phase{{Name: "write", State: factory.PhaseRunning, Round: 1}, {Name: "review", State: factory.PhasePending}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/v1/jobs/%d", one.ID)
	f.request(t, "POST", path+"/step_message", "", api.StepMessageSend{Step: "review", Text: "look at the loader"}, 409, nil)
	f.request(t, "POST", path+"/step_message", "", api.StepMessageSend{Step: "write", Round: 2, Text: "different attempt"}, 409, nil)
	var sent api.StepMessageSent
	f.request(t, "POST", path+"/step_message", "", api.StepMessageSend{Step: "write", Round: 1, Text: "use the new loader"}, 200, &sent)
	if sent.ID == "" || sent.Step != "write" {
		t.Fatalf("sent: %+v", sent)
	}

	var hb api.WorkerHeartbeat
	f.request(t, "POST", "/v1/workers/leases/"+other.Lease.ID+"/heartbeat", second.Credential, nil, 200, &hb)
	if len(hb.Signals) != 0 {
		t.Fatalf("another worker heard the step message: %+v", hb.Signals)
	}
	endpoint := "/v1/workers/leases/" + p.Lease.ID
	f.request(t, "POST", endpoint+"/heartbeat", first.Credential, nil, 200, &hb)
	if len(hb.Signals) != 1 || hb.Signals[0].Verb != lease.SignalStepMessage || hb.Signals[0].ID != sent.ID || hb.Signals[0].Round != 1 || hb.Signals[0].Step != "write" || hb.Signals[0].Words != "use the new loader" {
		t.Fatalf("step message signal: %+v", hb.Signals)
	}

	var page api.StepConversationPage
	f.request(t, "GET", path+"/steps/write/conversation", "", nil, 200, &page)
	if len(page.Messages) != 1 || page.Messages[0].State != factory.StepMessagePending || len(page.Rounds) != 0 {
		t.Fatalf("pending in the step's read: %+v", page)
	}

	receipt := api.WorkerReport{StepMessages: []factory.StepMessageReceipt{{ID: sent.ID, State: factory.StepMessageDelivered}}}
	f.request(t, "POST", endpoint+"/report", second.Credential, receipt, 403, nil)
	f.request(t, "POST", endpoint+"/report", first.Credential, receipt, 200, nil)
	f.request(t, "GET", path+"/steps/write/conversation", "", nil, 200, &page)
	if len(page.Messages) != 1 || page.Messages[0].State != factory.StepMessageDelivered {
		t.Fatalf("after the receipt: %+v", page.Messages)
	}
	hb = api.WorkerHeartbeat{}
	f.request(t, "POST", endpoint+"/heartbeat", first.Credential, nil, 200, &hb)
	if len(hb.Signals) != 0 {
		t.Fatalf("a settled step message was handed again: %+v", hb.Signals)
	}
	f.request(t, "POST", endpoint+"/report", first.Credential, api.WorkerReport{StepMessages: []factory.StepMessageReceipt{{ID: sent.ID, State: "heard"}}}, 422, nil)
}
