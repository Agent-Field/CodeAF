package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// threeSettings is the model's own question carrying three separate questions.
func threeSettings() session.Question {
	no := false
	return session.Question{
		ID: 11, Kind: session.QuestionAsk, Ask: session.AskChoice, Head: "Three settings for the small CLI tool", Reason: "the brief names none of them",
		Stakes: session.StakesReversible,
		Questions: []session.AskItem{
			{ID: "language", Question: "Which language?", Options: []session.AskItemOption{{ID: "go", Label: "Go", Recommended: true}, {ID: "rust", Label: "Rust"}}},
			{ID: "config format", Question: "Which config format?", Options: []session.AskItemOption{{ID: "toml", Label: "TOML", Recommended: true, Detail: "Comments allowed"}, {ID: "yaml", Label: "YAML"}}},
			{ID: "license", Question: "Which license?", Optional: true, AllowOther: &no, Options: []session.AskItemOption{{ID: "mit", Label: "MIT"}}},
		},
	}
}

func openedAsk(t *testing.T, conv *fakeConversation, rec *appRecorder, q session.Question) appwire.Ask {
	t.Helper()
	conv.raise(session.Event{Kind: session.EventQuestion, Question: &q})
	i := rec.waitFor(t, 5*time.Second, appAskEvent(appwire.EventAskOpened))
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return rec.data[i].(appwire.AskOpened).Ask
}

// A SEVERAL-QUESTION ASK REACHES THE DESK ONE ROW PER QUESTION and is answered
// by question id over asks.answer, with each answer handed to the engine by its
// label or the person's own words.
func TestAppSeveralQuestionAskIsListedAndAnsweredByQuestion(t *testing.T) {
	conv := &fakeConversation{}
	b, rec, agent := workBackend(t, conv)
	ask := openedAsk(t, conv, rec, threeSettings())
	raw, err := json.Marshal(ask.Questions)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"language","question":"Which language?","options":[{"id":"go","label":"Go","recommended":true},{"id":"rust","label":"Rust"}],"allow_other":true},` +
		`{"id":"config format","question":"Which config format?","options":[{"id":"toml","label":"TOML","recommended":true,"detail":"Comments allowed"},{"id":"yaml","label":"YAML"}],"allow_other":true},` +
		`{"id":"license","question":"Which license?","options":[{"id":"mit","label":"MIT"}],"allow_other":false,"optional":true}]`
	if string(raw) != want {
		t.Fatalf("the ask's questions on the wire:\n got %s\nwant %s", raw, want)
	}
	wire := newActionWire(t, b)
	if _, refusal := wire.call("asks.answer", map[string]any{"agent": agent.ID, "id": ask.ID, "answers": map[string]string{"language": "go", "license": "WTFPL"}}); refusal == nil {
		t.Fatal("an answer the license question cannot take, with a required question blank, was taken")
	}
	if _, refusal := wire.call("asks.answer", map[string]any{"agent": agent.ID, "id": ask.ID, "answers": map[string]string{"language": "go", "config format": "JSON5"}}); refusal != nil {
		t.Fatalf("asks.answer refused the answers: %v", refusal)
	}
	conv.mu.Lock()
	defer conv.mu.Unlock()
	if len(conv.answers) != 1 {
		t.Fatalf("the engine was handed %d answers", len(conv.answers))
	}
	got := conv.answers[0]
	if got.Answers["language"] != "Go" || got.Answers["config format"] != "JSON5" || len(got.LeftToAgent) != 1 || got.LeftToAgent[0] != "license" {
		t.Fatalf("the engine was handed %+v", got)
	}
}

// LET AGENT DECIDE on a several-question ask hands back every recommended
// answer, and a question with none is left to the agent.
func TestAppSeveralQuestionAskHandedBackTakesTheRecommendedAnswers(t *testing.T) {
	conv := &fakeConversation{}
	b, rec, agent := workBackend(t, conv)
	ask := openedAsk(t, conv, rec, threeSettings())
	if err := b.AnswerAskWith(agent.ID, ask.ID, appwire.AskAnswer{YouDecide: true}); err != nil {
		t.Fatal(err)
	}
	conv.mu.Lock()
	defer conv.mu.Unlock()
	got := conv.answers[0]
	if got.Answers["language"] != "Go" || got.Answers["config format"] != "TOML" || len(got.LeftToAgent) != 1 {
		t.Fatalf("the engine was handed %+v", got)
	}
}
