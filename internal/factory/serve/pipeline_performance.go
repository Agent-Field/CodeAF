package serve

import (
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// pipelinePerformance answers GET /v1/pipelines/performance?from=&to=: each
// readable pipeline's record over the factory's own calendar days
// ([api.PipelineRecords] says which jobs count and how). Like
// [Handler.spendRepos] it reads the job documents, so it sees every runner's
// jobs, through the queue's visibility ([Handler.forViewer]).
func (h *Handler) pipelinePerformance(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, h.seam.Load != nil) {
		return
	}
	q := r.URL.Query()
	zone := h.clock().Location()
	start, end, err := factory.SpendRange(q.Get("from"), q.Get("to"), zone)
	if err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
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
	out := api.PipelineRecords{From: q.Get("from"), To: q.Get("to"), TimeZone: zoneName(zone, os.LookupEnv, os.Readlink)}
	out.Pipelines = pipelineRecords(snap.Items, start, end)
	h.write(w, http.StatusOK, out)
}

// pipelineRecords is each pipeline's record over the jobs that ended in
// [start, end).
func pipelineRecords(items []factory.Item, start, end time.Time) []api.PipelineRecord {
	type tally struct {
		line   api.PipelineRecord
		costs  []float64
		proofs []float64
		stops  map[api.PipelineStop]int
	}
	byKey := map[[2]string]*tally{}
	for _, it := range items {
		how, pipe, repo := factory.JobDoneHow(it), strings.TrimSpace(it.SelectedPipeline), spendRepo(it)
		at := endedAt(it)
		if how == "" || pipe == "" || repo == "" || at.Before(start) || !at.Before(end) {
			continue
		}
		key := [2]string{repo, pipe}
		t := byKey[key]
		if t == nil {
			t = &tally{line: api.PipelineRecord{Repo: repo, Pipeline: pipe}, stops: map[api.PipelineStop]int{}}
			byKey[key] = t
		}
		t.line.Ended++
		if usd := factory.JobLifetimeSpent(it) + it.SpentCleared; usd > 0 {
			t.costs = append(t.costs, usd)
		}
		if d, ok := jobProofTook(it); ok {
			t.proofs = append(t.proofs, d.Seconds())
		}
		switch how {
		case "merged":
			t.line.Merged++
		case "answered":
			t.line.Answered++
		default:
			if step := stoppedAt(it); step != "" {
				t.stops[api.PipelineStop{Step: step, How: how}]++
			}
		}
	}
	out := make([]api.PipelineRecord, 0, len(byKey))
	for _, t := range byKey {
		line := t.line
		if len(t.costs) > 0 {
			line.MedianCostUSD, line.CostJobs = median(t.costs), len(t.costs)
		}
		if len(t.proofs) > 0 {
			line.MedianProofSeconds, line.ProofJobs = int64(median(t.proofs)), len(t.proofs)
		}
		line.Stops = make([]api.PipelineStop, 0, len(t.stops))
		for s, n := range t.stops {
			s.Jobs = n
			line.Stops = append(line.Stops, s)
		}
		sort.Slice(line.Stops, func(i, j int) bool {
			a, b := line.Stops[i], line.Stops[j]
			if a.Jobs != b.Jobs {
				return a.Jobs > b.Jobs
			}
			if a.Step != b.Step {
				return a.Step < b.Step
			}
			return a.How < b.How
		})
		out = append(out, line)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Repo != out[j].Repo {
			return out[i].Repo < out[j].Repo
		}
		return out[i].Pipeline < out[j].Pipeline
	})
	return out
}

// endedAt is when an ended job ended: its close, else its run's end or its
// last change ([factory.ShippedAt]).
func endedAt(it factory.Item) time.Time {
	if !it.DoneAt.IsZero() {
		return it.DoneAt
	}
	return factory.ShippedAt(it)
}

// jobProofTook is how long the job's last run took from its start to its step
// named proof finishing; false when that run finished no proof step.
func jobProofTook(it factory.Item) (time.Duration, bool) {
	s := it.Stream
	if s == nil || s.Started.IsZero() {
		return 0, false
	}
	for _, p := range s.Phases {
		if p.Name == "proof" && p.State == factory.PhaseDone && p.At.After(s.Started) {
			return p.At.Sub(s.Started), true
		}
	}
	return 0, false
}

// stoppedAt is the step an ended job stopped at: the step that failed, else
// the step its run was on. "" is a job whose run never reached a step.
func stoppedAt(it factory.Item) string {
	if it.Failure != nil && strings.TrimSpace(it.Failure.Step) != "" {
		return it.Failure.Step
	}
	if s := it.Stream; s != nil && s.Cur >= 0 && s.Cur < len(s.Phases) && s.Phases[s.Cur].State != factory.PhasePending {
		return s.Phases[s.Cur].Name
	}
	return ""
}
