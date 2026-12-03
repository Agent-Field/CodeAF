package appwire

import "github.com/Agent-Field/codeaf/internal/knowledge"

// FeatureKnowledgeSessionLessons is both the hello word and the method:
// knowledge.session_lessons {session} lists every published claim that chat
// taught, across all pages (Library Review detail, L05).
const FeatureKnowledgeSessionLessons = "knowledge.session_lessons"

type knowledgeSessionLessons interface {
	KnowledgeSessionLessons(session string) ([]knowledge.SessionLesson, error)
}

func init() {
	methods[FeatureKnowledgeSessionLessons] = typed(func(e Engine, p struct {
		Session string `json:"session"`
	}) (*[]knowledge.SessionLesson, error) {
		door, ok := e.(knowledgeSessionLessons)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "This version of codeaf cannot list a chat's lessons")
		}
		if p.Session == "" || len(p.Session) > 512 {
			return nil, Errorf(CodeBadParams, "Choose a chat")
		}
		out, err := door.KnowledgeSessionLessons(p.Session)
		out = nonNil(out)
		return &out, err
	})
}
