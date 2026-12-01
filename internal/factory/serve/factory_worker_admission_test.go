package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

func TestStopOnlyLeaseRejectsWorkerReports(t *testing.T) {
	o := newWSOrg(t)
	job := o.add(t, "abir")
	if err := o.st.Update(job.ID, func(it *factory.Item) error {
		it.State, it.Talk = factory.StateNeedsYou, "manager"
		it.Thread = []factory.Message{{ID: "pending", State: "pending"}}
		it.AgentField = &factory.AgentFieldRun{ExecutionID: "execution", RunID: "run", Status: "running"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := lease.NewDoors(o.h.workers.desk).StopAs(job.ID, "abir"); err != nil {
		t.Fatal(err)
	}
	var attached api.WorkerAttached
	o.do(t, "abir", "POST", "/v1/workers/attach", -1, api.WorkerAttach{Name: "runner"}, 201, &attached)
	var pulled api.WorkerPull
	o.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 200, &pulled)
	if !pulled.Lease.StopOnly {
		t.Fatalf("expected stop-only lease, got %+v", pulled.Lease)
	}
	path := "/v1/workers/leases/" + pulled.Lease.ID
	for _, report := range []api.WorkerReport{
		{Thread: []api.Message{{ID: "new", From: "manager", Text: "a model reply"}}},
		{Delivered: []string{"pending"}},
		{ModelQuote: &factory.JobModelQuote{}},
	} {
		o.request(t, "POST", path+"/report", attached.Credential, report, 400, nil)
	}
	o.request(t, "POST", path+"/done", attached.Credential, api.WorkerDone{State: "shipped"}, 400, nil)
	o.request(t, "POST", path+"/done", attached.Credential, api.WorkerDone{}, 200, nil)
}

func TestWorkerPeriodCapCountsChargeSettledBeforeReservation(t *testing.T) {
	o := newWSOrg(t)
	o.h.workers.wait = 80 * time.Millisecond
	spent := o.add(t, "santosh")
	o.add(t, "abir")
	o.do(t, "owner", "PATCH", "/v1/spending", -1, map[string]any{"weekly_limit_usd": 1, "expect": map[string]any{}}, 200, nil)
	var attached api.WorkerAttached
	o.do(t, "abir", "POST", "/v1/workers/attach", -1, api.WorkerAttach{Name: "runner"}, 201, &attached)

	// Settle the charge when the lease lock is first reached. The old
	// pre-lock period snapshot has already read the job at this point.
	var once sync.Once
	var settleErr error
	settled := false
	desk, err := lease.Open(o.st, lease.Options{Now: func() time.Time {
		once.Do(func() {
			settled = true
			settleErr = o.st.Update(spent.ID, func(it *factory.Item) error {
				it.Stream.Started = o.now
				it.Stream.Spent = 1
				return nil
			})
		})
		return o.now
	}})
	if err != nil {
		t.Fatal(err)
	}
	o.h.workers.desk = desk
	// Enter the authorized handler directly so the common request router's
	// pre-handler lease housekeeping cannot trigger the reservation seam.
	r := httptest.NewRequest("GET", "/v1/workers/pull", nil)
	r.Header.Set("Authorization", "Bearer "+attached.Credential)
	r = r.WithContext(context.WithValue(r.Context(), workerKey{}, lease.Worker{ID: attached.WorkerID, Handle: "abir", Machine: attached.RunnerID}))
	w := httptest.NewRecorder()
	o.h.pullWorker(w, r)
	if w.Code != 204 {
		t.Fatalf("pull with newly settled spend: got %d, want 204", w.Code)
	}
	if !settled {
		t.Fatal("the pull never reached the lease desk")
	}
	if settleErr != nil {
		t.Fatal(settleErr)
	}
}

func TestAppWorkerPullRefusesRevokedParentSession(t *testing.T) {
	o := newWSOrg(t)
	o.add(t, "abir")
	var attached api.WorkerAttached
	r := httptest.NewRequest("POST", "/v1/workers/attach", strings.NewReader(`{"name":"runner","handle":"abir"}`))
	r.Header.Set("Authorization", "Bearer "+o.tokens["abir"])
	r.Header.Set(api.WorkerBindSessionHeader, "1")
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatalf("attach: %d %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &attached); err != nil {
		t.Fatal(err)
	}
	var me api.Me
	o.do(t, "abir", "GET", "/v1/me", -1, nil, http.StatusOK, &me)
	o.do(t, "abir", "DELETE", "/v1/me/sessions/"+me.SessionID, -1, nil, http.StatusOK, nil)
	o.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 401, nil)
}
