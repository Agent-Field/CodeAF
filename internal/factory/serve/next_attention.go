package serve

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

const insufficientAttentionHistory = "Not enough history yet"

func (h *Handler) attentionRoutes() {
	h.route("/v1/workstreams/{id}/next-attention", map[string]http.HandlerFunc{http.MethodGet: h.nextAttention})
	h.route("/v1/workstreams/{id}/jobs/{job}/next-gate", map[string]http.HandlerFunc{http.MethodGet: h.nextJobGate})
}

func (h *Handler) nextAttention(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
	if h.failed(w, err) {
		return
	}
	now := h.clock()
	var next *api.Attention
	var oldest string
	for _, task := range tasks {
		for _, ask := range factory.OpenAsks(task) {
			if ask.LaterUntil > now.UTC().Format(time.RFC3339Nano) ||
				!factory.MayAnswerAsk(task, ask.ID, taskActor(v, ws), taskFallback(ws), now) {
				continue
			}
			if next == nil || ask.AskedAt < oldest {
				oldest = ask.AskedAt
				next = &api.Attention{WorkID: task.ID, Kind: "ask", AskID: ask.ID, Waiting: true}
			}
		}
	}
	if next != nil {
		h.write(w, http.StatusOK, api.AttentionResult{Next: next})
		return
	}
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	for _, job := range jobs {
		candidate := nextGate(job, jobs, v, now)
		if candidate == nil && job.State == factory.StateNeedsYou && (v.Solo || job.Person() == v.Handle && v.Handle != "") &&
			factory.WaitingApprover(job) == "" && job.QKind != "" && job.QKind != factory.QKindApprove {
			candidate = &api.Attention{WorkID: factory.TaskJobPrefix + strconv.Itoa(job.ID), JobID: job.ID, Kind: string(job.QKind), Waiting: true}
		}
		if candidate != nil && earlierAttention(candidate, next) {
			next = candidate
		}
	}
	if next == nil || !next.Waiting {
		var candidates []int
		var ids []string
		for i, task := range tasks {
			if mayForecastTaskAsk(ws, v, task, now) {
				candidates = append(candidates, i)
				ids = append(ids, task.ID)
			}
		}
		if len(candidates) != 0 {
			leases := h.taskLeases(map[string][]string{ws.ID: ids})
			history := h.config.Store.TaskTimingHistory()
			for _, i := range candidates {
				ask, err := nextTaskAsk(ws.ID, tasks[i], now, leases, history)
				if h.failed(w, err) {
					return
				}
				if ask != nil && earlierAttention(ask, next) {
					next = ask
				}
			}
		}
	}
	h.write(w, http.StatusOK, api.AttentionResult{Next: next})
}

func (h *Handler) nextJobGate(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	id, _ := strconv.Atoi(r.PathValue("job"))
	job, found := jobs[id]
	if !found {
		h.fail(w, http.StatusNotFound, "job not found")
		return
	}
	h.write(w, http.StatusOK, api.AttentionResult{Next: nextGate(job, jobs, v, h.clock())})
}

func mayForecastTaskAsk(ws factory.OrgWorkstream, v Viewer, task factory.WorkstreamTask, now time.Time) bool {
	if !hasAfiRun(task) {
		return false
	}
	// The task's owner (or its editors when owned by Everyone) would answer
	// its first own Ask. Stand-ins cannot answer an Ask that has not arrived.
	candidate := task
	candidate.State, candidate.Ask = factory.TaskNeeds, &factory.TaskAsk{}
	return factory.MayAnswer(candidate, taskActor(v, ws), factory.Standin{}, now)
}

func nextTaskAsk(ws string, task factory.WorkstreamTask, now time.Time, leases taskLeaseLookup, history *store.TaskTimingHistory) (*api.Attention, error) {
	run, found, err := leases(ws, task.ID)
	if err != nil || !found || run.Queued || run.Answered || run.Resumes != 0 {
		return nil, err
	}
	started, err := time.Parse(time.RFC3339Nano, run.Started)
	if err != nil || started.After(now) {
		return nil, nil
	}
	samples, err := history.Ask(task)
	if err != nil {
		return nil, err
	}
	out := &api.Attention{WorkID: task.ID, Kind: "ask"}
	setAttentionRange(out, started, now, samples)
	return out, nil
}

func earlierAttention(a, b *api.Attention) bool {
	switch {
	case b == nil:
		return true
	case a.Waiting != b.Waiting:
		return a.Waiting
	case a.Earliest != nil && b.Earliest == nil:
		return true
	case a.Earliest == nil && b.Earliest != nil:
		return false
	case a.Earliest != nil && !a.Earliest.Equal(*b.Earliest):
		return a.Earliest.Before(*b.Earliest)
	default:
		if a.JobID != b.JobID {
			return a.JobID < b.JobID
		}
		return a.WorkID < b.WorkID
	}
}

func nextGate(job factory.Item, history map[int]factory.Item, v Viewer, now time.Time) *api.Attention {
	if job.Stream == nil || (job.State != factory.StateRunning && job.State != factory.StateNeedsYou && job.State != factory.StateLanded) {
		return nil
	}
	out := &api.Attention{WorkID: factory.TaskJobPrefix + strconv.Itoa(job.ID), JobID: job.ID, Kind: "approval"}
	if gate, _, ok := factory.WaitingGateStage(job); ok && (v.Solo || factory.MayApprove(job, v.Handle, v.Operator)) {
		out.Gate, out.Waiting = gate.Name, true
		return out
	}
	stream := job.Stream
	if job.State != factory.StateRunning || stream.Paused || stream.Cur < 0 || stream.Cur >= len(stream.Phases) {
		return nil
	}
	for i := stream.Cur + 1; i < len(stream.Phases); i++ {
		phase := stream.Phases[i]
		if phase.Kind != factory.StageGate || (phase.State != factory.PhasePending && phase.State != "") {
			continue
		}
		idx := factory.StageIndex(job.Stages, phase.Name)
		if idx < 0 || !job.Stages[idx].On {
			continue
		}
		gate := job.Stages[idx]
		if gate.When != "" && gate.When != "always" {
			return nil
		}
		if factory.Automatic(job) && factory.StageApprover(job, gate) == "" && !factory.PersonOnly(gate) {
			return nil
		}
		if !v.Solo && !gateWaitsFor(gate, job, v) {
			return nil
		}
		out.Gate = gate.Name
		out.EstimateReason = insufficientAttentionHistory
		if i == stream.Cur+1 {
			setGateRange(out, stream.Phases[stream.Cur], history, now)
		}
		return out
	}
	return nil
}

func gateWaitsFor(gate factory.Stage, job factory.Item, v Viewer) bool {
	// The approver the gate waits on for this job: a per-path approver when
	// the job's files touch its path ([factory.StageApprover]).
	who := factory.StageApprover(job, gate)
	switch who {
	case factory.ApproverOperator:
		return v.Operator
	case "":
		return v.Handle != "" && (job.Person() == "" || job.Person() == v.Handle)
	default:
		return factory.NormalizeHandle(who) == v.Handle
	}
}

func setGateRange(out *api.Attention, active factory.Phase, history map[int]factory.Item, now time.Time) {
	if active.Started.IsZero() || active.State != factory.PhaseRunning {
		return
	}
	var samples []time.Duration
	for id, other := range history {
		if id == out.JobID || other.Stream == nil {
			continue
		}
		for i, phase := range other.Stream.Phases {
			if i == 0 || phase.Name != out.Gate || phase.Kind != factory.StageGate ||
				(phase.State != factory.PhaseWaiting && phase.State != factory.PhaseDone) {
				continue
			}
			previous := other.Stream.Phases[i-1]
			end := phase.Started
			if end.IsZero() {
				// Approval steps can go straight to waiting without a start stamp.
				end = previous.At
			}
			if previous.Name == active.Name && previous.Kind == active.Kind && previous.State == factory.PhaseDone &&
				!previous.Started.IsZero() && end.After(previous.Started) {
				samples = append(samples, end.Sub(previous.Started))
				break
			}
		}
	}
	setAttentionRange(out, active.Started, now, samples)
}

func setAttentionRange(out *api.Attention, started, now time.Time, samples []time.Duration) {
	out.Observations = len(samples)
	if len(samples) < 3 {
		out.EstimateReason = insufficientAttentionHistory
		return
	}
	out.EstimateReason = ""
	earliest := maxTime(now, started.Add(slices.Min(samples)))
	latest := maxTime(now, started.Add(slices.Max(samples)))
	out.Earliest, out.Latest = &earliest, &latest
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
