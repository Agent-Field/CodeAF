package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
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

func TestRunnerSessionLivenessLeavesActivityAndFloorUnchanged(t *testing.T) {
	o := newWSOrg(t)
	job := o.add(t, "abir")
	desk := o.h.workers.desk
	held, err := desk.Pull(lease.Worker{ID: "expired-worker", Handle: "abir"})
	if err != nil || held.Job != job.ID {
		t.Fatalf("hold: %+v, %v", held, err)
	}
	claims, err := os.ReadFile(desk.Path())
	if err != nil {
		t.Fatal(err)
	}
	o.now = held.ExpiresAt.Add(time.Minute)
	token := o.tokens["abir"]
	key := sessionHash(token)
	activity := func() accessSession {
		o.h.sessions.mu.Lock()
		defer o.h.sessions.mu.Unlock()
		return o.h.sessions.ids[key]
	}
	before := activity()
	const path = api.RunnerSessionPath
	w := identityRequest(o.h, "GET", path, "", token, nil)
	after := activity()
	if !after.lastSeen.Equal(before.lastSeen) || !after.expires.Equal(before.expires) {
		t.Error("liveness changed the parent session's activity or idle expiry")
	}
	if raw, err := os.ReadFile(desk.Path()); err != nil || string(raw) != string(claims) {
		t.Errorf("liveness changed the expired lease: %v", err)
	}
	var got struct {
		SessionID string `json:"session_id"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.SessionID != before.id {
		t.Fatalf("liveness: %d %s", w.Code, w.Body)
	}
	o.now = before.expires
	o.request(t, "GET", path, token, nil, http.StatusUnauthorized, nil)
	if saved := activity(); !saved.expires.Equal(before.expires) {
		t.Fatal("an expired liveness check rewrote the saved session")
	}
}

func TestWorkerOrgMonthlyCapRechecksAnUnchangedFloorAfterRollover(t *testing.T) {
	o := newWSOrg(t)
	o.h.workers.wait = 80 * time.Millisecond
	o.now = time.Date(o.now.Year(), o.now.Month()+1, 1, 0, 0, 0, 0, time.UTC).Add(-time.Second)
	ws := o.create(t, "abir", api.WorkstreamNew{Name: "October work"})
	at := o.now.Add(-time.Hour).Format(time.RFC3339Nano)
	if _, err := o.st.AddSpend(ws.ID, store.Spend{At: at, By: "abir", USD: 1, Key: "october-receipt"}); err != nil {
		t.Fatal(err)
	}
	job := o.add(t, "abir")
	o.do(t, "owner", "PUT", "/v1/org/monthly-cap", -1, map[string]any{"limit_usd": 1}, 200, nil)
	var attached api.WorkerAttached
	o.do(t, "abir", "POST", "/v1/workers/attach", -1, api.WorkerAttach{Name: "runner"}, 201, &attached)
	if err := o.h.checkOrgMonthlyCap(0); !errors.Is(err, errOrgMonthlyCap) {
		t.Fatalf("fixture is not at its October cap: %v", err)
	}
	o.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 204, nil)
	before, idle := o.h.idleFloor()
	o.now = o.now.Add(2 * time.Second)
	if err := o.h.checkOrgMonthlyCap(0); err != nil {
		t.Fatalf("fixture did not clear its October cap at %s: %v", o.now, err)
	}
	if after, stillIdle := o.h.idleFloor(); !idle || !stillIdle || before != after {
		t.Fatal("fixture changed the floor at rollover")
	}
	var pulled api.WorkerPull
	o.request(t, "GET", "/v1/workers/pull", attached.Credential, nil, 200, &pulled)
	if pulled.Lease.Job != job.ID {
		t.Fatalf("worker leased job %d, want %d", pulled.Lease.Job, job.ID)
	}
}
