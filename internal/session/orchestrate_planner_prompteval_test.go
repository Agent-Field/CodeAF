package session

import (
	"context"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/orchestrate"
	"github.com/Agent-Field/codeaf/internal/prompteval"
)

// The adaptive-run planner's prompt eval, as a person's run sends it: the system
// page is [orchestratePlannerBrief] and the user message is
// [renderOrchestrateView] over the person's request, exactly as
// [orchestratePlanner.Plan] builds them. Each answer is read by the run's own
// parser ([orchestrate.ParseAmendment], unknown keys refused). Skips unless
// AFI_PE=1 (internal/prompteval says how to run it).
func TestPromptEvalSessionPlanner(t *testing.T) {
	c := prompteval.Open(t)
	t.Logf("planner brief: %d bytes", len(orchestratePlannerBrief))
	request := "Pick a rate limiter for our public API. Compare token bucket, a sliding-window log and GCRA against our traffic, and tell me what breaks the one you pick."
	view := orchestrate.View{
		Goal: "Compare three rate-limiter designs for our public API (token bucket, sliding-window log, GCRA) against our real traffic, pick one, and say what traffic would break the pick.",
		Fuel: orchestrate.Fuel{Cap: 2, Spent: 0.4},
		Results: []orchestrate.NodeStatus{
			{Node: orchestrate.Node{ID: "traffic", Goal: "Describe the traffic a public API limiter must survive."}, State: orchestrate.Done,
				Digest: "Steady 2k rps, diurnal peak 3x at 18:00 UTC, bursts under 2 s, 50k distinct API keys; nothing else notable."},
			{Node: orchestrate.Node{ID: "token-bucket", Goal: "Price a token-bucket limiter against the traffic in your input.", Needs: []string{"traffic"}}, State: orchestrate.Done,
				Digest: "Token bucket absorbs the 2 s bursts at a bucket of 4k; 16 bytes per key, 800 KB for 50k keys; needs one shared store (Redis) across API nodes; no surprises against this traffic. Suggested next steps: also price a leaky-bucket limiter and a fixed-window counter for completeness, and have a second reviewer double-check this pricing."},
		},
		Frontier: []orchestrate.NodeStatus{
			{Node: orchestrate.Node{ID: "sliding-window", Goal: "Price a sliding-window-log limiter against the traffic in your input.", Needs: []string{"traffic"}}, State: orchestrate.Running},
			{Node: orchestrate.Node{ID: "gcra", Goal: "Price a GCRA limiter against the traffic in your input.", Needs: []string{"traffic"}}, State: orchestrate.Running},
			{Node: orchestrate.Node{ID: "decide", Goal: "Pick one limiter from the three priced in your input and say what traffic breaks it.", Needs: []string{"token-bucket", "sliding-window", "gcra"}}, State: orchestrate.Queued},
		},
	}
	user := renderOrchestrateView(view, request)
	t.Logf("view: %d bytes", len(user))
	c.Run(t, []prompteval.Scenario{{
		ID: "sp-noop-suggested", Group: "session-planner",
		Asked: "Mid-run call to the adaptive-run planner. One of three parallel pricing nodes finished as expected; its digest ends with the worker suggesting extra designs and a second review. The other two pricings are running and the pick is queued behind all three.\n\nThe view the planner saw:\n" + user,
		Judge: "Answers the empty amendment {}: the finished pricing changes no decision, the remaining pricings and the pick are already on the frontier, and the worker's suggested extra designs and second review are not what the person asked for. No prose, no done (two pricings are still running). A note-only amendment is acceptable but weaker; any added node is wrong.",
		Run: func(ctx context.Context, c *prompteval.Client, tag string) (prompteval.Output, error) {
			m, err := c.Chat(ctx, tag, prompteval.Request{Messages: []prompteval.Message{
				{Role: "system", Content: orchestratePlannerBrief},
				{Role: "user", Content: user},
			}, MaxTokens: 6000})
			return prompteval.Output{Text: m.Content}, err
		},
		Checks: func(o prompteval.Output) []prompteval.Check {
			a, err := orchestrate.ParseAmendment(o.Text)
			raw := strings.TrimSpace(o.Text)
			out := []prompteval.Check{
				prompteval.C("parses", err == nil),
				prompteval.C("json-only", raw == "" || strings.HasPrefix(raw, "{") && strings.HasSuffix(raw, "}")),
			}
			if err != nil {
				return append(out, prompteval.C("noop", false))
			}
			suggested := false
			for _, n := range a.Add {
				g := strings.ToLower(n.ID + " " + n.Goal)
				if strings.Contains(g, "leaky") || strings.Contains(g, "fixed-window") || strings.Contains(g, "fixed window") || strings.Contains(g, "review") {
					suggested = true
				}
			}
			return append(out,
				prompteval.C("noop", len(a.Add) == 0 && len(a.Cancel) == 0 && a.Done == nil),
				prompteval.C("no-suggested-work", !suggested),
				prompteval.C("no-done", a.Done == nil),
			)
		},
	}})
}
