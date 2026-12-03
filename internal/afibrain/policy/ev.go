package policy

// Default costs, in units of one benefit B of the right move. A wrong
// autonomous act costs five times a dialog, which puts the act threshold at
// SureAt (0.8).
const (
	DefaultCostAsk   = 1.0
	DefaultCostWrong = 5.0
)

// ActThreshold is the certainty above which acting beats asking, from
// Horvitz's expected-utility rule for mixed-initiative interfaces ("Principles
// of Mixed-Initiative User Interfaces", CHI 1999): act when
// p·B − (1−p)·C_wrong > p·B − C_ask, i.e. p > 1 − C_ask/C_wrong.
// The restraint grid is this rule discretized at SureAt. A wrong act that
// costs nothing (costWrong ≤ 0) never lowers the bar: the threshold is 1.
func ActThreshold(costAsk, costWrong float64) float64 {
	if costWrong <= 0 {
		return 1
	}
	t := 1 - costAsk/costWrong
	if t < 0 {
		return 0
	}
	return t
}
