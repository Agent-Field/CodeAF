package appwire

// FeatureKnowledgeBuildEstimate names an engine that serves
// knowledge.build_estimate, whose knowledge.build takes cap_usd, and whose
// snapshot build carries cap_usd and cap_spent_usd.
const FeatureKnowledgeBuildEstimate = "knowledge.build_estimate"

// KnowledgeBuildEstimate is what a Personal Library build would read and
// roughly cost, before anything is spent. USD is an estimate, never a bill:
// the cap the person confirms on knowledge.build is what is enforced.
type KnowledgeBuildEstimate struct {
	Estimate bool    `json:"estimate"`
	USD      float64 `json:"usd"`
	// SuggestedCapUSD is the estimate with headroom, rounded up to 50 cents.
	SuggestedCapUSD float64 `json:"suggested_cap_usd"`
	Model           string  `json:"model"`
	// Chats and Jobs are the saved journals learning would read (excluded
	// chats left out); InputBytes is their size.
	Chats      int   `json:"chats"`
	Jobs       int   `json:"jobs"`
	InputBytes int64 `json:"input_bytes"`
}

// KnowledgeBuildEstimator quotes a build and starts one under a cap.
type KnowledgeBuildEstimator interface {
	KnowledgeBuildEstimate() (KnowledgeBuildEstimate, error)
	KnowledgeBuildCapped(capUSD float64) error
}

func init() {
	methods[FeatureKnowledgeBuildEstimate] = typed(func(e Engine, _ struct{}) (*KnowledgeBuildEstimate, error) {
		q, ok := e.(KnowledgeBuildEstimator)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot estimate a Library build")
		}
		out, err := q.KnowledgeBuildEstimate()
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
