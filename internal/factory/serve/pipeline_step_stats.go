package serve

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// pipelineStepStats is how each step did on repo's jobs the caller may see,
// counting the runs that ended within api.StepStatsWindow days of now. A
// skipped step, a step still running and a job the caller cannot see are not
// counted; nothing is estimated.
func (h *Handler) pipelineStepStats(r *http.Request, repo string, now time.Time) []api.StepStat {
	if h.seam.Load == nil {
		return nil
	}
	s, err := h.seam.Load()
	if err != nil {
		return nil
	}
	from := now.Add(-api.StepStatsWindow * 24 * time.Hour)
	sight := h.jobSight(r)
	byStep := map[string]*api.StepStat{}
	took := map[string][]float64{}
	for _, it := range s.Items {
		if it.Stream == nil || !factory.IsIssueJob(it) || !strings.EqualFold(factory.RepoOf(it), repo) || !sight(it) {
			continue
		}
		for _, ph := range it.Stream.Phases {
			if ph.Name == "" || ph.At.Before(from) || ph.At.After(now) {
				continue
			}
			if ph.State != factory.PhaseDone && ph.State != factory.PhaseFailed {
				continue
			}
			row := byStep[ph.Name]
			if row == nil {
				row = &api.StepStat{Step: ph.Name}
				byStep[ph.Name] = row
			}
			row.Runs++
			if ph.State == factory.PhaseDone {
				row.Passed++
			} else {
				row.Failed++
			}
			row.CostUSD += ph.StepCost()
			if !ph.Started.IsZero() && !ph.At.Before(ph.Started) {
				took[ph.Name] = append(took[ph.Name], float64(ph.At.Sub(ph.Started).Milliseconds()))
			}
		}
	}
	out := make([]api.StepStat, 0, len(byStep))
	for name, row := range byStep {
		if len(took[name]) > 0 {
			row.MedianMS = int64(median(took[name]))
		}
		out = append(out, *row)
	}
	slices.SortFunc(out, func(a, b api.StepStat) int { return cmp.Compare(a.Step, b.Step) })
	return out
}
