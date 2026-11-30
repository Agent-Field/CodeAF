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
	if !h.requireVerb(w, h.seam.Hold != nil && h.seam.Load != nil) {
		return
	}
	if !h.decode(w, r, &struct{}{}, true) {
		return
	}
	snap, err := h.seam.Load()
	if h.failed(w, err) {
		return
	}
	snap, _, _ = h.forViewer(r, snap)
	if h.authFailed(w, r) {
		return
	}
	out := api.JobsPaused{Paused: []int{}, Refused: []api.JobPauseRefusal{}}
	pause := h.jobPost("pause", true, h.pauseJob)
	for _, job := range snap.Items {
		if r.Context().Err() != nil {
			return
		}
		if !factory.IsIssueJob(job) || !batchPauseCandidate(job) {
			continue
		}
		one := r.Clone(r.Context())
		id := strconv.Itoa(job.ID)
		one.SetPathValue("id", id)
		one.URL.Path = "/v1/jobs/" + id + "/pause"
		one.Body = http.NoBody
		one.ContentLength = 0
		if factory.CanPauseRecovery(job) && h.recoveryPauseAvailable() {
			current := h.withVersion(api.FromItem(job))
			expect := api.Expect{State: current.State, Version: &current.Version}
			if current.Step != nil {
				expect.Step = current.Step.Name
			}
			data, _ := json.Marshal(map[string]api.Expect{"expect": expect})
			one.Body = io.NopCloser(bytes.NewReader(data))
			one.ContentLength = int64(len(data))
		}
		reply := pauseReply{header: http.Header{}}
		pause(&reply, one)
		if reply.status >= 200 && reply.status < 300 {
			out.Paused = append(out.Paused, job.ID)
			continue
		}
		var refusal refusalBody
		if json.Unmarshal(reply.body.Bytes(), &refusal) != nil || refusal.Error == "" {
			refusal.Error = "The Factory did not confirm the pause."
		}
		out.Refused = append(out.Refused, api.JobPauseRefusal{Job: job.ID, Reason: refusal.Error})
	}
	h.write(w, http.StatusOK, out)
}

func batchPauseCandidate(job factory.Item) bool {
	if job.DoneHow == "closed_locally" || factory.RecoveryPaused(job) || (job.Stream != nil && job.Stream.Paused) {
		return false
	}
	state := factory.JobState(job)
	return state == api.StateQueued || state == api.StateRunning || factory.CanPauseRecovery(job)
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
