package session

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/plandb"
)

// AppTaskCheck is one check a task's run ran (W06 "Checks"): its label, how
// its verdict was earned (run: the declared commands were re-run; reading:
// the checker judged from what it saw), the outcome, each declared command's
// recorded exit, how long it took and the checker's own words.
type AppTaskCheck struct {
	Label   string
	Basis   string // "run" or "reading"
	Outcome string // "passed", "failed" or "running"
	Runs    []AppTaskCheckRun
	Seconds int64
	Notes   string
}

// AppTaskCheckRun is one declared command and the exit it produced.
type AppTaskCheckRun struct {
	Command string
	Exit    int
}

// appTaskChecks reads every check task under the run's root, in the order
// they finished. A run check's outcome is its exits (all zero passed); a
// reading check's is its status. Nothing here is a model's claim about exits.
func appTaskChecks(all []*plandb.Task, root string) []AppTaskCheck {
	return appTaskChecksIn(newPlanIndex(all), root)
}

// appTaskChecksIn is [appTaskChecks] over an index a listing already built.
func appTaskChecksIn(tree *planIndex, root string) []AppTaskCheck {
	if root == "" {
		return nil
	}
	var out []AppTaskCheck
	for _, t := range tree.run(root) {
		if t.Role != plandb.RoleCheck {
			continue
		}
		c := AppTaskCheck{Label: strings.TrimSpace(t.Title), Basis: t.VerdictBasis.Kind, Notes: strings.TrimSpace(t.Result)}
		if c.Basis == "" {
			c.Basis = "reading"
		}
		switch t.Status {
		case plandb.StatusDone:
			c.Outcome = "passed"
		case plandb.StatusFailed:
			c.Outcome = "failed"
		default:
			c.Outcome = "running"
		}
		for _, ran := range t.VerdictBasis.Runs {
			c.Runs = append(c.Runs, AppTaskCheckRun{Command: ran.Command, Exit: ran.ExitCode})
			if ran.ExitCode != 0 && c.Outcome != "running" {
				c.Outcome = "failed"
			}
		}
		if !t.CompletedAt.IsZero() && !t.CreatedAt.IsZero() && t.CompletedAt.After(t.CreatedAt) {
			c.Seconds = int64(t.CompletedAt.Sub(t.CreatedAt).Seconds())
		}
		if len(c.Notes) > 600 {
			c.Notes = c.Notes[:600]
		}
		out = append(out, c)
	}
	return out
}
