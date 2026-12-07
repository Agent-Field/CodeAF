package appwire

// FeatureKnowledgeHoldLearned names an engine that serves knowledge.hold,
// whose snapshot carries hold_learned and whose page heads carry held.
const FeatureKnowledgeHoldLearned = "knowledge.hold_learned"

// KnowledgeHold is the Library's "Changes wait for review" setting.
type KnowledgeHold struct {
	On bool `json:"on"`
}

// KnowledgeHolder keeps learned pages back until the person accepts them.
type KnowledgeHolder interface {
	KnowledgeHold(on bool) (KnowledgeHold, error)
}

func init() {
	// knowledge.hold {on} switches "Changes wait for review". On: each page
	// learning newly writes from chats is listed with held and
	// review_pending, and stays out of search, links and answers until
	// knowledge.review accepts it. Pages already in the Library when the hold
	// is switched on stay published. Off: every held page appears.
	methods["knowledge.hold"] = typed(func(e Engine, p struct {
		On bool `json:"on"`
	}) (*KnowledgeHold, error) {
		h, ok := e.(KnowledgeHolder)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot hold learned pages for review")
		}
		out, err := h.KnowledgeHold(p.On)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
