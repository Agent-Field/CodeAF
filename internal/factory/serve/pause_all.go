package serve

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func (h *Handler) pauseAllJobs(w http.ResponseWriter, r *http.Request) {
	done, refused, ok := h.batchHold(w, r, "pause", h.pauseJob, batchPauseCandidate)
	if ok {
		h.write(w, http.StatusOK, api.JobsPaused{Paused: done, Refused: refused})
	}
}

func (h *Handler) resumeAllJobs(w http.ResponseWriter, r *http.Request) {
	done, refused, ok := h.batchHold(w, r, "resume", h.guarded("resume", h.holdVerb(false)), batchResumeCandidate)
	if ok {
		h.write(w, http.StatusOK, api.JobsResumed{Resumed: done, Refused: refused})
	}
}

func (h *Handler) batchHold(w http.ResponseWriter, r *http.Request, verb string, action jobAction, candidate func(factory.Item) bool) ([]int, []api.JobPauseRefusal, bool) {
	if !h.requireVerb(w, h.seam.Hold != nil && h.seam.Load != nil) {
		return nil, nil, false
	}
	if !h.decode(w, r, &struct{}{}, true) {
		return nil, nil, false
	}
	snap, err := h.seam.Load()
	if h.failed(w, err) {
		return nil, nil, false
	}
	snap, _, _ = h.forViewer(r, snap)
	if h.authFailed(w, r) {
		return nil, nil, false
	}
	done, refused := []int{}, []api.JobPauseRefusal{}
	apply := h.jobPost(verb, true, action)
	for _, job := range snap.Items {
		if r.Context().Err() != nil {
			return nil, nil, false
		}
		if !factory.IsIssueJob(job) || !candidate(job) {
			continue
		}
		one := r.Clone(r.Context())
		id := strconv.Itoa(job.ID)
		one.SetPathValue("id", id)
		one.URL.Path = "/v1/jobs/" + id + "/" + verb
		one.Body = http.NoBody
		one.ContentLength = 0
		current := h.withVersion(api.FromItem(job))
		if current.Version > 0 && (verb == "resume" || factory.CanPauseRecovery(job) && h.recoveryPauseAvailable()) {
			expect := api.Expect{State: current.State, Version: &current.Version}
			if current.Step != nil {
				expect.Step = current.Step.Name
			}
			data, _ := json.Marshal(map[string]api.Expect{"expect": expect})
			one.Body = io.NopCloser(bytes.NewReader(data))
			one.ContentLength = int64(len(data))
		}
		reply := pauseReply{header: http.Header{}}
		apply(&reply, one)
		if reply.status >= 200 && reply.status < 300 {
			done = append(done, job.ID)
			continue
		}
		var refusal refusalBody
		if json.Unmarshal(reply.body.Bytes(), &refusal) != nil || refusal.Error == "" {
			refusal.Error = "The Factory did not confirm the " + verb + "."
		}
		refused = append(refused, api.JobPauseRefusal{Job: job.ID, Reason: refusal.Error})
	}
	return done, refused, true
}

func batchPauseCandidate(job factory.Item) bool {
	if job.DoneHow == "closed_locally" || factory.RecoveryPaused(job) || (job.Stream != nil && job.Stream.Paused) {
		return false
	}
	state := factory.JobState(job)
	return state == api.StateQueued || state == api.StateRunning || factory.CanPauseRecovery(job)
}

func batchResumeCandidate(job factory.Item) bool {
	return (job.State == factory.StateRunning || job.State == factory.StateQueued) &&
		job.Stream != nil && job.Stream.Paused && !factory.StoppedByPerson(job)
}

// pauseReply captures one result without sending its individual HTTP envelope.
type pauseReply struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (p *pauseReply) Header() http.Header         { return p.header }
func (p *pauseReply) WriteHeader(status int)      { p.status = status }
func (p *pauseReply) Write(b []byte) (int, error) { return p.body.Write(b) }
