package serve_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

func followDecision() factory.Item {
	const head = "1111111111111111111111111111111111111111"
	report := strings.Repeat("The worker says these checks passed. ", 24) + "It suggests accepting the results."
	return factory.Item{
		State: factory.StateNeedsYou, Autonomy: factory.AutonomyAuto, Assignee: "sam", Cap: 5, Publish: "pr", HeadCommit: head,
		QKind: "scope", Question: report,
		Asking:      &factory.Asked{Stage: factory.FollowPRStep, With: factory.AskedYou, Question: report},
		PullRequest: &factory.PullRequest{Number: 28, State: factory.PROpen, HeadSHA: head, ChecksRead: true, Draft: true, ReviewsRead: true, Mergeable: factory.MergeableYes, CI: "ci ✓", ReadinessKey: "snapshot", Checks: factory.PRChecks{Passed: 1}},
		FollowUp:    &factory.PRFollowUp{Kind: "readiness", Reason: report, State: "needs_you", HeadSHA: head, Attempt: 1, Limit: 3},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: factory.FollowPRStep, Kind: factory.StageChat, State: factory.PhaseWaiting, Round: 1,
			Result: &factory.StageResult{Notes: []string{
				"Unresolved verification command failed: .venv/bin/python -m pytest -k test_one · completed; no later measured covering pass",
				"Unresolved verification command failed: .venv/bin/python -m pytest -k test_two · completed; no later measured covering pass",
			}},
		}}},
	}
}

func instruction(id string, version int, words string) string {
	return fmt.Sprintf(`{"yes":true,"question_id":%q,"words":%q,"expect":{"version":%d,"state":"needs_you"}}`, id, words, version)
}

func TestFollowDecisionRequiresOwnerExactQuestionAndCurrentHead(t *testing.T) {
	f := newV2Jobs(t)
	it := f.create(t, followDecision())
	j := f.read(t, it)
	if j.NeedsYou == nil || j.NeedsYou.Question == nil {
		t.Fatal("no question")
	}
	q := j.NeedsYou.Question
	if !j.Can.Answer || !j.FollowUp.CanRetryReadiness || q.Kind != "text" || q.Asks != "sam" || q.FromStep != factory.FollowPRStep || q.WhoCanAnswer != factory.WhoJobPerson || j.NeedsYou.WhoCanAnswer != factory.WhoJobPerson || len(q.Options) != 0 || j.Can.AcceptStep || j.Can.Merge {
		t.Fatalf("wrong capabilities: %+v, %+v", j.Can, q)
	}
	if !strings.Contains(q.Text, "2") || len(q.Text) > 90 || len(j.AutonomyWhy) > 60 || j.FollowUp.Reason != it.Question || j.FollowUp.BlockedBy != "verification" || j.FollowUp.UnverifiedChecks != 2 {
		t.Fatalf("question %q, mode %q, blocked by %q", q.Text, j.AutonomyWhy, j.FollowUp.BlockedBy)
	}
	legacy := it
	legacy.FollowUp = nil
	if q.ReadID != api.QuestionID(legacy) || q.ID == q.ReadID {
		t.Fatal("the legacy read mark and head-bound write key must remain distinct")
	}
	const words = "Check both cases on this branch."
	body := instruction(q.ID, j.Version, "   "+words+"  ")
	f.person = "mei"
	if other := f.read(t, it); other.Can.Answer || other.FollowUp.CanRetryReadiness {
		t.Fatal("someone else can authorize a paid round")
	}
	f.post(t, it, "answer", body, 403)
	f.person = "sam"
	f.post(t, it, "answer", instruction("q42.fake", j.Version, words), 409)
	f.post(t, it, "answer", instruction(q.ReadID, j.Version, words), 409)
	f.post(t, it, "answer", instruction(fmt.Sprintf("q%d", it.ID), j.Version, words), 409)
	f.post(t, it, "answer", instruction(q.ID, j.Version+1, words), 409)
	f.post(t, it, "answer", instruction(q.ID, j.Version, "  "), 422)
	f.post(t, it, "answer", `{"words":"yes"}`, 422)
	f.post(t, it, "answer", fmt.Sprintf(`{"question_id":%q,"choice":"try_once_more","expect":{"version":%d,"state":"needs_you"}}`, q.ID, j.Version), 422)
	if v, _ := f.st.Revision(it.ID); v != j.Version {
		t.Fatal("one refusal changed the job")
	}
	f.post(t, it, "answer", body, 200)
	f.post(t, it, "answer", body, 409)
	got, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != factory.StateQueued || got.FollowUp.Kind != "pr" || got.FollowUp.Attempt != 2 || !strings.Contains(got.FollowUp.Request, words) || !got.PullRequest.Draft || got.Asking != nil || got.Question != "" || len(got.AnsweredQuestions) != 1 {
		t.Fatalf("follow %+v, state %s, answers %d", got.FollowUp, got.State, len(got.AnsweredQuestions))
	}
	a := got.AnsweredQuestions[0]
	if a.ID != q.ID || a.Answer == nil || a.Answer.By != "sam" || a.Answer.Text != words {
		t.Fatalf("answer %+v", a.Answer)
	}
	if current := f.read(t, it); current.Can.Answer || current.NeedsYou != nil {
		t.Fatal("resolved prompt still open")
	}
}

func TestFollowDecisionRefusesIneligibleWait(t *testing.T) {
	for name, edit := range map[string]func(*factory.Item){
		"changed head":  func(it *factory.Item) { it.PullRequest.HeadSHA = strings.Repeat("2", 40) },
		"missing head":  func(it *factory.Item) { it.FollowUp.HeadSHA = "" },
		"paused":        func(it *factory.Item) { it.Manual = true },
		"budget":        func(it *factory.Item) { it.Stream.Spent = it.Cap },
		"no actual ask": func(it *factory.Item) { it.Asking = nil; it.FollowUp.BlockedBy = factory.FollowBlockedCheckAccess },
	} {
		t.Run(name, func(t *testing.T) {
			f := newV2Jobs(t)
			item := followDecision()
			edit(&item)
			it := f.create(t, item)
			j := f.read(t, it)
			if j.Can.Answer || j.FollowUp.CanRetryReadiness {
				t.Fatal("free reply offered")
			}
			f.post(t, it, "answer", instruction(api.QuestionID(it), j.Version, "continue"), 409)
			if v, _ := f.st.Revision(it.ID); v != j.Version {
				t.Fatal("changed a blocked job")
			}
		})
	}
}

func TestFollowDecisionNeedsServingCapability(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	f.seam.Answer = nil
	f.h = serve.New(f.seam, f.cfg)
	it := f.create(t, followDecision())
	j := f.read(t, it)
	if j.Can.Answer || j.FollowUp.CanRetryReadiness {
		t.Fatal("the worker cannot take the answer")
	}
	f.post(t, it, "answer", instruction(api.QuestionID(it), j.Version, "check both"), 501)
}

func TestFollowDecisionReadinessOnlyChecksTheSameDraft(t *testing.T) {
	for name, edit := range map[string]func(*factory.Item){
		"pending":      func(it *factory.Item) { it.PullRequest.Checks.Pending = 1 },
		"changed head": func(it *factory.Item) { it.PullRequest.HeadSHA = strings.Repeat("a", 40) },
		"not a draft":  func(it *factory.Item) { it.PullRequest.Draft = false },
		"new review":   func(it *factory.Item) { it.PullRequest.Feedback = "add tests" },
		"no snapshot":  func(it *factory.Item) { it.PullRequest.ReadinessKey = "" },
		"maintenance":  func(it *factory.Item) { it.FollowUp.Kind = "pr" },
		"taken over":   func(it *factory.Item) { it.Manual = true },
	} {
		t.Run(name, func(t *testing.T) {
			f := newV2Jobs(t)
			item := followDecision()
			edit(&item)
			it := f.create(t, item)
			j := f.read(t, it)
			if j.FollowUp.CanRetryReadiness {
				t.Fatal("offered a readiness retry")
			}
			f.post(t, it, "control", fmt.Sprintf(`{"mode":"resume_pipeline","retry_readiness":true,"expect":{"state":"needs_you","version":%d}}`, j.Version), 409)
			if v, _ := f.st.Revision(it.ID); v != j.Version {
				t.Fatal("refused retry changed the job")
			}
		})
	}
	f := newV2Jobs(t)
	it := f.create(t, followDecision())
	j := f.read(t, it)
	body := fmt.Sprintf(`{"mode":"resume_pipeline","expect":{"state":"needs_you","version":%d}}`, j.Version)
	f.post(t, it, "control", `{"mode":"resume_pipeline"}`, 422)
	f.person = "mei"
	f.post(t, it, "control", body, 403)
	f.person = "sam"
	f.post(t, it, "control", body, 200)
	f.post(t, it, "control", body, 409)
	got, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.PullRequest.Draft || got.FollowUp.Kind != "readiness" || got.FollowUp.Attempt != 1 || got.FollowUp.Request != "" || got.State != factory.StateQueued || len(got.AnsweredQuestions) != 1 || got.AnsweredQuestions[0].Answer.Text != "Retry readiness" {
		t.Fatalf("unexpected retry: %+v", got.FollowUp)
	}
}

func TestFollowDecisionCannotBeDelegatedOrClearedByGenericResume(t *testing.T) {
	f := newV2Jobs(t)
	f.st.AskMainAgent(func(factory.Item) bool { return true })
	it := f.create(t, followDecision())
	j := f.read(t, it)
	if factory.ManagerStop(it) != "" || j.NeedsYou == nil || !j.Can.Answer {
		t.Fatal("verification question went to the main agent")
	}
	f.post(t, it, "manager_decide", `{"decision":"resume_pipeline","words":"repair"}`, 409)
	f.post(t, it, "manager_decide", `{"decision":"wait_github"}`, 409)
	f.post(t, it, "control", `{"mode":"resume_pipeline","by":"main_agent","words":"repair"}`, 422)
	f.post(t, it, "control", fmt.Sprintf(`{"mode":"resume_pipeline","words":"repair","expect":{"state":"needs_you","version":%d}}`, j.Version), 422)
	if v, _ := f.st.Revision(it.ID); v != j.Version {
		t.Fatal("a rejected action changed the job")
	}
	f.post(t, it, "control", `{"mode":"take_over"}`, 200)
	if got, _ := f.st.Get(it.ID); !got.Manual || got.FollowUp.Attempt != 1 {
		t.Fatal("taking over should still work without starting a round")
	}
}

func TestFollowDecisionHeadBoundKeyAndRetainedReport(t *testing.T) {
	f := newV2Jobs(t)
	item := followDecision()
	item.Question = factory.FollowPrompt(item)
	item.Asking.Question = item.Question
	it := f.create(t, item)
	old := f.read(t, it)
	q := old.NeedsYou.Question
	if q.ReadID != "" {
		t.Fatal("a new question used a legacy read mark")
	}
	if err := f.st.Update(it.ID, func(cur *factory.Item) error {
		cur.PullRequest.HeadSHA = strings.Repeat("b", 40)
		cur.FollowUp.HeadSHA = cur.PullRequest.HeadSHA
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	now := f.read(t, it)
	if now.NeedsYou.Question.ID == q.ID {
		t.Fatal("a new head reused the same instruction key")
	}
	f.post(t, it, "answer", instruction(q.ID, now.Version, "check again"), 409)
	f.post(t, it, "control", fmt.Sprintf(`{"mode":"resume_pipeline","expect":{"state":"needs_you","version":%d}}`, old.Version), 409)
	f.post(t, it, "answer", instruction(now.NeedsYou.Question.ID, now.Version, "check again"), 200)
	kept, err := f.st.Get(it.ID)
	if err != nil || len(kept.AnsweredQuestions) != 1 || kept.AnsweredQuestions[0].Why != item.FollowUp.Reason {
		t.Fatal("lost the full report in decision history")
	}
}

func TestFollowUpChecksReachOnlyTheWorker(t *testing.T) {
	f := newV2Jobs(t)
	it := f.create(t, followDecision())
	j := f.read(t, it)
	f.post(t, it, "answer", instruction(j.NeedsYou.Question.ID, j.Version, "Check both cases again."), 200)
	for _, path := range []string{"/v1/queue", fmt.Sprintf("/v1/jobs/%d", it.ID)} {
		reply := verbRequest(f.h, "GET", path, "")
		checkJSON(t, reply, 200)
		body := reply.Body.String()
		if !strings.Contains(body, `"follow_up"`) || strings.Contains(body, `"unmeasured"`) {
			t.Errorf("reader %s lost follow-up or exposed local checks", path)
		}
	}
	attached := verbRequest(f.h, "POST", "/v1/workers/attach", fmt.Sprintf(`{"name":"laptop","handle":%q}`, it.Person()))
	checkJSON(t, attached, 201)
	var worker api.WorkerAttached
	if err := json.Unmarshal(attached.Body.Bytes(), &worker); err != nil {
		t.Fatal(err)
	}
	reply := authed(f.h, "GET", "/v1/workers/pull", worker.Credential, "")
	checkJSON(t, reply, 200)
	var pull api.WorkerPull
	if err := json.Unmarshal(reply.Body.Bytes(), &pull); err != nil {
		t.Fatal(err)
	}
	want := []string{".venv/bin/python -m pytest -k test_one", ".venv/bin/python -m pytest -k test_two"}
	got := api.ToItem(pull.Job).FollowUp
	if got == nil || !slices.Equal(got.Unmeasured, want) {
		t.Fatal("worker did not receive both outstanding checks")
	}
}
