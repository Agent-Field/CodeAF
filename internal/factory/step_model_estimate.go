package factory

import (
	"slices"
	"strings"
	"time"
)

// StepModelEstimate is what one finished try of a step will likely cost on
// one model: the median of the step's finished tries on that model in one
// repository ([Phase.RoundModelCosts]). It is an estimate from history,
// never a quote: Rounds and Since are its basis.
type StepModelEstimate struct {
	Model  string
	USD    float64
	Rounds int
	Since  time.Time
}

// StepModelEstimates reads every finished try of the step named step on
// repo's jobs among items (a try is finished when its round has a line in
// [Phase.Rounds]) and answers, per answering model, the median of what that
// model cost in a try, by model name. A try still running is not counted,
// and a model with no finished try is absent. The caller passes only the jobs
// its reader may see.
func StepModelEstimates(items []Item, repo, step string) []StepModelEstimate {
	repo, step = strings.TrimSpace(repo), strings.TrimSpace(step)
	type sample struct {
		usd []float64
		at  time.Time
	}
	by := map[string]*sample{}
	for _, it := range items {
		if it.Stream == nil || !strings.EqualFold(strings.TrimSpace(it.Repo), repo) {
			continue
		}
		for _, ph := range it.Stream.Phases {
			if ph.Name != step || len(ph.RoundModelCosts) == 0 {
				continue
			}
			seen := map[int]bool{}
			for _, line := range ph.Rounds {
				if seen[line.Round] {
					continue
				}
				seen[line.Round] = true
				for model, usd := range ph.RoundModelCosts[line.Round] {
					if usd <= 0 {
						continue
					}
					s := by[model]
					if s == nil {
						s = &sample{}
						by[model] = s
					}
					s.usd = append(s.usd, usd)
					if !line.At.IsZero() && (s.at.IsZero() || line.At.Before(s.at)) {
						s.at = line.At
					}
				}
			}
		}
	}
	out := make([]StepModelEstimate, 0, len(by))
	for model, s := range by {
		out = append(out, StepModelEstimate{Model: model, USD: stepMedian(s.usd), Rounds: len(s.usd), Since: s.at})
	}
	slices.SortFunc(out, func(a, b StepModelEstimate) int { return strings.Compare(a.Model, b.Model) })
	return out
}

// stepMedian is the middle of xs (the mean of the two middles for an even count).
func stepMedian(xs []float64) float64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	n := len(s)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}
