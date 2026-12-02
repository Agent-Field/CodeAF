package factory

import "strings"

// PlanSummaryMost is the longest plan summary a job carries, in bytes, cut at
// a word with an ellipsis: a queue row's one line, not the plan.
const PlanSummaryMost = 160

// PlanSummaryOf is the one line a job's finished plan opens with, as the plan
// wrote it (a Markdown heading's marks taken off), at most [PlanSummaryMost]
// long. It answers "" exactly where [PlanFilesOf] answers nil for want of a
// finished plan: no plan step, two of them, or a plan not finished this
// round; and also for a plan that wrote no words.
func PlanSummaryOf(it Item) string {
	if it.Stream == nil {
		return ""
	}
	k := -1
	for i := range it.Stream.Phases {
		if strings.EqualFold(strings.TrimSpace(it.Stream.Phases[i].Name), "plan") {
			if k >= 0 {
				return ""
			}
			k = i
		}
	}
	if k < 0 || !planFinished(it, k) {
		return ""
	}
	for _, line := range strings.Split(it.Stream.Phases[k].Result.Output, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		if line != "" {
			return firstLines(line, PlanSummaryMost)
		}
	}
	return ""
}
