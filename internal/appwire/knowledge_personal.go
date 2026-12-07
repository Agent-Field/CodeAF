package appwire

import "github.com/Agent-Field/codeaf/internal/knowledge"

// FeatureKnowledgePersonal announces source-free creation in the profile Library.
const FeatureKnowledgePersonal = "knowledge.personal_pages"

type KnowledgePersonal interface {
	KnowledgeReview(knowledge.ReviewRequest) (knowledge.ReviewResult, error)
	KnowledgeCollectionCreate(string) (knowledge.Collection, error)
	KnowledgePageCreate(knowledge.PageCreate) (KnowledgePageWrite, error)
	KnowledgePagePublish(KnowledgePageRevision) (KnowledgePageWrite, error)
	KnowledgePageMove(knowledge.PageMove) (KnowledgePageWrite, error)
	KnowledgeTopicsUpdate(knowledge.TopicUpdate) (KnowledgeRevision, error)
}

type KnowledgePageRevision struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
}

type KnowledgePageWrite struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
}

func knowledgeExtension[L, P, R any](call func(L, P) (R, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		lib, ok := e.(L)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "This version of codeaf does not support this Library action")
		}
		value, err := call(lib, p)
		return &value, err
	})
}

func init() {
	methods["knowledge.review"] = knowledgeExtension(KnowledgePersonal.KnowledgeReview)
	methods["knowledge.topics.update"] = knowledgeExtension(KnowledgePersonal.KnowledgeTopicsUpdate)
	methods["knowledge.collections.create"] = knowledgeExtension(func(l KnowledgePersonal, p struct {
		Title string `json:"title"`
	}) (knowledge.Collection, error) {
		return l.KnowledgeCollectionCreate(p.Title)
	})
	methods["knowledge.pages.create"] = knowledgeExtension(KnowledgePersonal.KnowledgePageCreate)
	methods["knowledge.pages.publish"] = knowledgeExtension(KnowledgePersonal.KnowledgePagePublish)
	methods["knowledge.pages.move"] = knowledgeExtension(KnowledgePersonal.KnowledgePageMove)
}
