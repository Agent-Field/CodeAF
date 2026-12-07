package appwire

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

type sessionLessonsEngine struct {
	*fakeEngine
	asked string
}

func (e *sessionLessonsEngine) KnowledgeSessionLessons(s string) ([]knowledge.SessionLesson, error) {
	e.asked = s
	return []knowledge.SessionLesson{{Page: "relay", Title: "Relay", Claim: "port", Text: "Use 7443"}}, nil
}

func TestSessionLessonsMethodAsksForTheChat(t *testing.T) {
	e := &sessionLessonsEngine{fakeEngine: &fakeEngine{}}
	out, err := methods[FeatureKnowledgeSessionLessons].call(e, json.RawMessage(`{"session":"chat-a"}`))
	if err != nil || e.asked != "chat-a" {
		t.Fatalf("asked %q: %v", e.asked, err)
	}
	if got := *(out.(*[]knowledge.SessionLesson)); len(got) != 1 || got[0].Page != "relay" {
		t.Fatalf("lessons = %+v", got)
	}
	if _, err := methods[FeatureKnowledgeSessionLessons].call(e, json.RawMessage(`{}`)); err == nil {
		t.Fatal("empty chat accepted")
	}
}
