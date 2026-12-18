package serve

import (
	"fmt"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Taking over revokes the automatic worker before opening an ordinary chat.
// Resuming reconciles the worktree through the pipeline, never publishes it blindly.
func (h *Handler) controlJob(w http.ResponseWriter, r *http.Request, it factory.Item) {
	var body struct {
		Mode           string `json:"mode"`
		RetryReadiness bool   `json:"retry_readiness,omitempty"`
		Words          string `json:"words,omitempty"`
		// By is who resumes the pipeline when it is not the person: the job's
		// main agent deciding a stop (manager_decide.go). It changes only who
		// the Follow PR round is told asked for it.
		By     string      `json:"by,omitempty"`
		Expect *api.Expect `json:"expect,omitempty"`
	}
	if !h.decode(w, r, &body, false) || !h.fresh(w, r, it, "control", body.Expect) || !h.owns(w, r, it) {
		return
	}
	// A readiness retry never falls through to the general resume path,
	// which can withdraw another worker or queue a maintenance round.
	if body.RetryReadiness || (factory.FollowDecision(it) && !it.Manual && body.Mode == "resume_pipeline") {
		if body.Mode != "resume_pipeline" || strings.TrimSpace(body.Words) != "" || body.By != "" {
			h.fail(w, 422, "A readiness retry takes no instructions.")
			return
		}
		unlock, err := h.lockConsent()
		if h.failed(w, err) {
			return
		}
		defer unlock()
		h.decideFollow(w, r, it, api.QuestionID(it), "", body.Expect, true)
		return
	}
	if body.Mode == factory.AutonomyAuto || body.Mode == factory.AutonomyManual {
		if strings.TrimSpace(body.Words) != "" {
			h.fail(w, 422, "Auto/Manual mode changes do not accept instructions")
			return
		}
		h.setAutonomy(w, r, it, body.Mode)
		return
	}
	if factory.RecoveryPaused(it) {
		h.finish(w, run.StepControlRefusal(factory.DecisionPauseDetail(it)))
		return
	}
	if factory.JobState(it) == api.StateDone || it.Publishing {
		h.fail(w, 409, "Finished or publishing jobs cannot change control.")
		return
	}
	if body.Mode != "take_over" && body.Mode != "resume_pipeline" {
		h.fail(w, 422, "mode must be take_over or resume_pipeline")
		return
	}
	if body.Mode == "take_over" && factory.UnderWay(it) {
		if h.seam.Stop == nil {
			h.fail(w, 422, "This runner cannot stop automatic work.")
			return
		}
		var err error
		if h.workers != nil && h.workers.desk != nil {
			err = lease.NewDoors(h.workers.desk).Withdraw(it.ID)
		} else {
			err = h.seam.Stop(it.ID)
		}
		if h.failed(w, err) {
			return
		}
	}
	if body.Mode == "resume_pipeline" && it.QKind == "results_not_saved" {
		if h.workers == nil {
			h.fail(w, 422, "Saved results need the original runner to reconnect.")
			return
		}
		err := h.config.Store.Update(it.ID, func(cur *factory.Item) error {
			if cur.QKind != "results_not_saved" || cur.Manual {
				return fmt.Errorf("the result-save block changed")
			}
			cur.ReportRetryAt = time.Now().UTC()
			return nil
		})
		if err == nil {
			_, err = h.workers.desk.SignalIfHeld(it.ID, lease.Signal{Verb: lease.SignalReconcile})
		}
		h.finish(w, err)
		return
	}
	// A ROUND STILL PARKED ON ITS QUESTION IS LET GO BEFORE THE PIPELINE
	// RESUMES. A step that asked its person keeps its runner's hold while it
	// waits. Resume pipeline took the question down and queued the job without
	// telling that runner, so the job read queued while the one runner that
	// could take it sat parked on an answer nobody could give any more, its
	// hold renewed for ever (found by the scenario tests, 2026-11-17). The
	// hold is withdrawn as Take over withdraws it, and the queued work is the
	// next pull's.
	if body.Mode == "resume_pipeline" && h.workers != nil && h.workers.desk != nil {
		if h.failed(w, lease.NewDoors(h.workers.desk).Withdraw(it.ID)) {
			return
		}
	}
	err := h.config.Store.Update(it.ID, func(cur *factory.Item) error {
		if body.Mode == "resume_pipeline" && !cur.Manual && factory.FollowDecision(*cur) {
			return run.StepControlRefusal("Follow PR needs a decision on the current question.")
		}
		if factory.RecoveryPaused(*cur) {
			return run.StepControlRefusal(factory.DecisionPauseDetail(*cur))
		}
		wasManual := cur.Manual
		if body.Mode == "resume_pipeline" {
			factory.ClearPersonStop(cur)
		}
		cur.Manual = body.Mode == "take_over"
		cur.WithdrawMerge()
		cur.StopUndo = nil
		cur.Approval = nil
		if cur.Manual {
			if cur.PullRequest != nil && cur.FollowUp != nil {
				factory.EnsureFollowPR(cur)
			}
			cur.Question, cur.QKind = "Automation paused. Continue in the working chat; Resume pipeline checks your changes and continues.", "manual"
			cur.State = factory.StateNeedsYou
			return nil
		}
		cur.Question, cur.QKind = "", ""
		cur.Failure = nil
		cur.Asking = nil
		prOpen := cur.PullRequest != nil && cur.PullRequest.State == factory.PROpen
		if wasManual && !prOpen && cur.Stream != nil && !slices.Contains(cur.Notes, factory.GaveBackNote) {
			cur.Notes = append(cur.Notes, factory.GaveBackNote)
		}
		if words := strings.TrimSpace(body.Words); words != "" {
			cur.Notes = append(cur.Notes, words)
		}
		if prOpen {
			if cur.FollowUp == nil {
				factory.WatchPublishedPR(cur)
			}
			f := cur.FollowUp
			if h.config.Record != nil {
				if consent, e := h.config.Record.Trailer(r.Context(), cur.ID); e == nil {
					f.PublishConsent = consent
					f.AutoPush = true
				}
			}
			f.State = "watching"
			f.EventKey = ""
			f.Attempt = 0
			if f.Kind == "readiness" && !wasManual && strings.TrimSpace(body.Words) == "" {
				// Retry the failed final review, including the same snapshot.
				// A generic repair request would force edits instead and the
				// old reviewing cursor would suppress an unchanged-head retry.
				f.Readiness = nil
				f.Request = ""
			} else {
				who := "The person"
				if body.By == factory.OfferByMainAgent {
					who = "The job's main agent"
				}
				f.Request = who + " resumed the pipeline. Inspect the current worktree and manual conversation changes, verify them, and maintain this PR. " + strings.TrimSpace(body.Words)
			}
			// A PUBLISH THAT FAILED IS OVER ONCE THE PIPELINE RESUMES: the round
			// queued here makes the next head, and that head gets an approval
			// of its own. Left on the job, the old failure went on reading
			// "retry publishing" over a commit its approval no longer covered,
			// and the retry was refused (found by the scenario tests,
			// 2026-11-17).
			cur.PublishError, cur.PublishStatus, cur.PublishAnyway = "", nil, nil
			cur.State = factory.StateShipped
			factory.QueueCIFollowUp(cur, time.Now().UTC())
		} else if cur.Stream != nil {
			if wasManual && checkAgain(cur, time.Now().UTC()) {
				return nil
			}
			cur.Stream.Paused = false
			factory.ClearQueueHold(cur)
			cur.Stream.Ended = time.Time{}
			cur.State = factory.StateQueued
			i := cur.Stream.Cur
			if i >= 0 && i < len(cur.Stream.Phases) {
				cur.Stream.Phases[i].State = factory.PhaseRunning
				cur.Stream.Phases[i].Result = nil
				cur.Stream.Phases[i].Failure = nil
			}
		}
		return nil
	})
	h.finish(w, err)
}

// checkAgain is giving back a taken-over job: THE PERSON'S COMMITS ARE CHECKED
// AGAIN, so the run goes on from the first check or review that had already
// passed, with every step after it ([factory.CheckAgainFrom]). It says false
// when there is none to go back to, or when the rerun is refused (a spent
// budget): the job then resumes from its step as before.
func checkAgain(it *factory.Item, now time.Time) bool {
	from := factory.CheckAgainFrom(it.Stages, it.Stream.Phases, it.Stream.Cur)
	if from >= it.Stream.Cur {
		return false
	}
	return run.StepControl(it, it.Stream.Phases[from].Name, true, "", now) == nil
}
