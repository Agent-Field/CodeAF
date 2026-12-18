package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

func reviewedMerge(t *testing.T, f *peopleV2Fixture, it factory.Item) map[string]any {
	t.Helper()
	rev, err := f.st.Revision(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"confirmed": true, "repo": it.Repo, "pr": it.PullRequest.Number, "base_branch": "main", "commit": it.PullRequest.HeadSHA, "expect": api.Expect{Version: &rev}}
}

func TestMergeRequiresFreshExplicitHumanReview(t *testing.T) {
	f, it := mergeFixture(t, nil)
	path := fmt.Sprintf("/v1/jobs/%d/merge", it.ID)
	// Simulate an already open PR, as on issue 21 in Northwind Studio.
	err := f.st.Update(it.ID, func(cur *factory.Item) error {
		cur.Autonomy = factory.AutonomyAuto
		cur.Repo = "zeropoint95/factory-playground"
		cur.Num = 21
		cur.PullRequest.Number = 26
		cur.PullRequest.URL = "https://github.com/zeropoint95/factory-playground/pull/26"
		cur.PullRequest.BaseBranch = "main"
		cur.MergePolicy = &factory.MergePolicy{Auto: true}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	it, err = f.st.GetSaved(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	var queue api.Queue
	f.request(t, "GET", "/v1/queue", "operator-secret", nil, 200, &queue)
	var detail api.Job
	f.request(t, "GET", fmt.Sprintf("/v1/jobs/%d", it.ID), "operator-secret", nil, 200, &detail)
	if len(queue.Jobs) == 0 {
		t.Fatal("empty queue")
	}
	for _, job := range []api.Job{queue.Jobs[0], detail} {
		if job.PR == nil || job.PR.Number != 26 || job.PR.BaseBranch != "main" || job.PR.HeadSHA != mergeTestHead {
			t.Fatalf("review fields missing: %+v", job.PR)
		}
	}
	for key, value := range map[string]any{"repo": "another/repo", "pr": 25, "base_branch": "Main", "commit": strings.Repeat("a", 40), "confirmed": false, "expect": nil} {
		req := reviewedMerge(t, f, it)
		req[key] = value
		f.request(t, "POST", path, "operator-secret", req, 409, nil)
	}
	for _, req := range []any{nil, map[string]string{"commit": mergeTestHead}} {
		f.request(t, "POST", path, "operator-secret", req, 409, nil)
	}
	if saved, _ := f.st.GetSaved(it.ID); saved.Merging != nil {
		t.Fatalf("unconfirmed: %+v", saved.Merging)
	}
	req := reviewedMerge(t, f, it)
	f.request(t, "POST", path, "operator-secret", req, 200, nil)
	f.request(t, "POST", path, "operator-secret", req, 409, nil)
	if err := f.st.Update(it.ID, func(cur *factory.Item) error {
		cur.HeadCommit = strings.Repeat("b", 40)
		cur.PullRequest.HeadSHA = cur.HeadCommit
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(factory.MergeUndo)
	f.request(t, "GET", fmt.Sprintf("/v1/jobs/%d", it.ID), "operator-secret", nil, 200, nil)
	if saved, _ := f.st.GetSaved(it.ID); saved.Merging == nil || saved.Merging.State != factory.MergeFailed {
		t.Fatalf("changed approval during undo: %+v", saved.Merging)
	}
	events, err := f.cfg.Record.Since(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	confirmed, refused := false, false
	for _, e := range events {
		if e.Job != it.ID {
			continue
		}
		if e.Kind == record.MergeQueued {
			t.Fatal("queued stale head")
		}
		if e.Kind == record.MergeAsked {
			confirmed = e.Handle == "owner" && !e.At.IsZero() && strings.Contains(e.Detail, "zeropoint95/factory-playground") && strings.Contains(e.Detail, "#26") && strings.Contains(e.Detail, "main") && strings.Contains(e.Detail, mergeTestHead)
		}
		if e.Kind == record.MergeRefused && confirmed {
			refused = true
		}
	}
	if !confirmed || !refused {
		t.Fatalf("missing review trail: %+v", events)
	}
}

func TestMergeRefusesDelegatedCredentialsEvenWithReviewFields(t *testing.T) {
	f, it := mergeFixture(t, nil)
	data, err := json.Marshal(reviewedMerge(t, f, it))
	if err != nil {
		t.Fatal(err)
	}
	for _, ctx := range []context.Context{
		context.WithValue(t.Context(), agentCallKey{}, agentCall{handle: "owner"}),
		context.WithValue(t.Context(), workerKey{}, true),
		context.WithValue(t.Context(), phoneDecisionContext{}, true),
	} {
		req := httptest.NewRequestWithContext(ctx, "POST", fmt.Sprintf("/v1/jobs/%d/merge", it.ID), strings.NewReader(string(data)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.h.mergeJob(w, req, it)
		if w.Code != 403 || !strings.Contains(w.Body.String(), factory.MergeReviewRequired) {
			t.Fatalf("delegated merge: %d %s", w.Code, w.Body)
		}
	}
	if saved, _ := f.st.GetSaved(it.ID); saved.Merging != nil {
		t.Fatal("delegated merge saved")
	}
}

func TestMergeConfirmationTeamAssigneeAndReplay(t *testing.T) {
	f, it := mergeFixture(t, nil)
	f.h.Close()
	f.cfg.Mode = api.FactoryTeam
	f.h = New(f.seam, f.cfg)
	t.Cleanup(f.h.Close)
	path := fmt.Sprintf("/v1/jobs/%d", it.ID)
	req := reviewedMerge(t, f, it)
	if err := f.st.Update(it.ID, func(cur *factory.Item) error { cur.Title = "new job title"; return nil }); err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", path+"/merge", "operator-secret", req, 409, nil)
	req = reviewedMerge(t, f, it)
	f.request(t, "POST", path+"/merge", "operator-secret", req, 200, nil)
	f.request(t, "POST", path+"/undo", "operator-secret", nil, 200, nil)
	f.request(t, "POST", path+"/merge", "operator-secret", req, 409, nil)
	if err := f.st.Update(it.ID, func(cur *factory.Item) error { cur.Assignee = "another"; return nil }); err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", path+"/merge", "operator-secret", reviewedMerge(t, f, it), 403, nil)
	if saved, _ := f.st.GetSaved(it.ID); saved.Merging != nil {
		t.Fatal("unconfirmed merge saved")
	}
}

func TestMergeRefusedAtWriteBoundaryIsNotRetried(t *testing.T) {
	status, reason := classify(factory.MergeRefusal(factory.MergeReviewRequired))
	if status != 409 || reason != "merge_refused" {
		t.Fatalf("merge refusal classified as %d %s", status, reason)
	}
}

func TestMergeConsentEndsOnOwnershipChange(t *testing.T) {
	for _, reason := range []string{"revoked", "reassigned", "unassigned", "queued"} {
		t.Run(reason, func(t *testing.T) {
			f, it := mergeFixture(t, nil)
			path := fmt.Sprintf("/v1/jobs/%d", it.ID)
			f.request(t, "POST", path+"/merge", "operator-secret", reviewedMerge(t, f, it), 200, nil)
			if reason == "queued" {
				f.now = f.now.Add(factory.MergeUndo)
				f.request(t, "GET", path, "operator-secret", nil, 200, nil)
			}
			if reason == "revoked" {
				if err := f.h.workers.desk.UnassignPerson("owner"); err != nil {
					t.Fatal(err)
				}
			} else if err := f.st.Update(it.ID, func(cur *factory.Item) error {
				cur.Assignee, cur.Starter, cur.Taker = "", "", ""
				if reason != "unassigned" {
					cur.Assignee = "another"
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := f.st.Update(it.ID, func(cur *factory.Item) error {
				cur.Assignee = "owner"
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			f.now = f.now.Add(factory.MergeUndo)
			f.request(t, "GET", path, "operator-secret", nil, 200, nil)
			if saved, err := f.st.GetSaved(it.ID); err != nil || saved.Merging != nil || saved.State == factory.StateQueued {
				t.Fatalf("revived merge or work after ownership changed: state=%q merge=%+v err=%v", saved.State, saved.Merging, err)
			}
		})
	}
}

func TestMergeConsentEndsOnStopOrTakeOver(t *testing.T) {
	for _, action := range []string{"take_over", "stop", "stop after publication"} {
		t.Run(action, func(t *testing.T) {
			f, it := mergeFixture(t, nil)
			path := fmt.Sprintf("/v1/jobs/%d", it.ID)
			if action == "stop after publication" {
				if err := f.st.Update(it.ID, func(cur *factory.Item) error {
					cur.MarkPublishing("opened", "", "", f.now)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			f.request(t, "POST", path+"/merge", "operator-secret", reviewedMerge(t, f, it), 200, nil)
			if action == "take_over" {
				f.request(t, "POST", path+"/control", "operator-secret", map[string]string{"mode": action}, 200, nil)
			} else {
				f.request(t, "POST", path+"/stop", "operator-secret", nil, 200, nil)
			}
			checkWithdrawn := func() {
				t.Helper()
				if saved, err := f.st.GetSaved(it.ID); err != nil || saved.Merging != nil {
					t.Fatalf("merge after control change: %+v, err=%v", saved.Merging, err)
				}
			}
			checkWithdrawn()
			f.now = f.now.Add(factory.MergeUndo)
			f.request(t, "GET", path, "operator-secret", nil, 200, nil)
			f.request(t, "POST", path+"/merge", "operator-secret", reviewedMerge(t, f, it), 409, nil)
			f.request(t, "POST", path+"/control", "operator-secret", map[string]string{"mode": "resume_pipeline"}, 200, nil)
			f.request(t, "GET", path, "operator-secret", nil, 200, nil)
			checkWithdrawn()
		})
	}
}

func TestMergeRefusalDoesNotBlockAnotherJobsApproval(t *testing.T) {
	for reason, change := range map[string]func(*factory.Item){
		"no longer shipped": func(cur *factory.Item) { cur.State = factory.StateNeedsYou },
		"lost access":       func(cur *factory.Item) { cur.Tier = factory.TierStranger },
	} {
		t.Run(reason, func(t *testing.T) {
			f, it := mergeFixture(t, nil)
			path := fmt.Sprintf("/v1/jobs/%d", it.ID)
			f.request(t, "POST", path+"/merge", "operator-secret", reviewedMerge(t, f, it), 200, nil)
			if err := f.st.Update(it.ID, func(cur *factory.Item) error {
				change(cur)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			f.h.seam.Answer = func(int, bool, string) error { return nil }
			other, err := f.st.Create(factory.Item{
				Title: "another plan", Repo: it.Repo, Assignee: "owner", State: factory.StateNeedsYou,
				Question: factory.ApproveQuestion("plan"), QKind: factory.QKindApprove,
				Approval: &factory.Approval{Kind: "plan", State: "approving", DecidedBy: "owner", At: f.now, UndoUntil: f.now.Add(factory.MergeUndo)},
			})
			if err != nil {
				t.Fatal(err)
			}
			f.now = f.now.Add(factory.MergeUndo)
			f.request(t, "GET", path, "operator-secret", nil, 200, nil)
			if saved, err := f.st.GetSaved(it.ID); err != nil || saved.Merging == nil || saved.Merging.State != factory.MergeFailed {
				t.Errorf("unsettled merge: %+v, err=%v", saved.Merging, err)
			}
			if saved, err := f.st.GetSaved(other.ID); err != nil || saved.Approval == nil || saved.Approval.State != "approved" {
				t.Fatalf("other job's approval: %+v, err=%v", saved.Approval, err)
			}
		})
	}
}

func TestUndoStopOfQueuedMergeRestoresOnlyTheOpenPR(t *testing.T) {
	f, it := mergeFixture(t, nil)
	path := fmt.Sprintf("/v1/jobs/%d", it.ID)
	f.request(t, "POST", path+"/merge", "operator-secret", reviewedMerge(t, f, it), 200, nil)
	f.now = f.now.Add(factory.MergeUndo)
	f.request(t, "GET", path, "operator-secret", nil, 200, nil)
	f.request(t, "POST", path+"/stop", "operator-secret", nil, 200, nil)
	f.request(t, "POST", path+"/undo", "operator-secret", nil, 200, nil)
	if saved, err := f.st.GetSaved(it.ID); err != nil || saved.Merging != nil || saved.State != factory.StateShipped {
		t.Errorf("Undo revived work: state=%s merge=%+v err=%v", saved.State, saved.Merging, err)
	}
	var worker api.RunnerAttached
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", api.RunnerAttach{Runner: "mbp", Name: "mbp", Owner: "owner"}, 201, &worker)
	req := httptest.NewRequest("GET", "/v1/runners/pull", nil)
	req.Header.Set("Authorization", "Bearer "+worker.Credential)
	req.Header.Set(api.WorkerMergeReviewHeader, "1")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatalf("new worker received withdrawn work: %d", w.Code)
	}

	// Only a fresh review can send the merge, once, to a new worker.
	f.request(t, "POST", path+"/merge", "operator-secret", reviewedMerge(t, f, it), 200, nil)
	f.now = f.now.Add(factory.MergeUndo)
	var pull api.RunnerPull
	pullReviewedMerge(t, f, worker.Credential, &pull)
	if len(pull.Signals) != 1 || pull.Signals[0].Verb != lease.SignalMerge || pull.Signals[0].Words != mergeTestHead {
		t.Fatalf("signals after a fresh review: %+v", pull.Signals)
	}
}
