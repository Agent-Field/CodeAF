package session

// Several separate questions in one ask: each with its own suggested answers,
// answered together, and read back by the asker one line per question.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const askThreeSettings = `{"head":"Three settings for the small CLI tool","kind":"choice","reason":"the brief names none of them","stakes":"reversible",` +
	`"questions":[` +
	`{"id":"language","question":"Which language?","options":[{"id":"go","label":"Go","recommended":true},{"label":"Rust"}]},` +
	`{"id":"config format","question":"Which config format?","options":[{"id":"toml","label":"TOML","recommended":true},{"id":"yaml","label":"YAML"}]},` +
	`{"id":"license","question":"Which license?","optional":true,"allow_other":false,"options":[{"id":"mit","label":"MIT"},{"id":"apache","label":"Apache-2.0"}]}]}`

// raiseThreeSettings asks the three-settings question with the turn parked on
// it, and hands back the question on screen and what the call returns.
func raiseThreeSettings(t *testing.T) (*Agent, Question, <-chan string) {
	t.Helper()
	a := askTestAgent(t, true)
	done := make(chan string, 1)
	go func() {
		text, _, _ := a.executeAsk(context.Background(), json.RawMessage(askThreeSettings))
		done <- text
	}()
	return a, waitForOneQuestion(t, a), done
}

func readAskResult(t *testing.T, done <-chan string) string {
	t.Helper()
	select {
	case text := <-done:
		return text
	case <-time.After(2 * time.Second):
		t.Fatal("the parked ask never returned")
	}
	return ""
}

// SEVERAL SETTINGS ARE SEVERAL QUESTIONS, and the asker reads each answer by
// question, with the ones nobody answered named as left to it.
func TestAnAskWithSeveralQuestionsIsAnsweredOneLinePerQuestion(t *testing.T) {
	a, q, done := raiseThreeSettings(t)
	if len(q.Questions) != 3 {
		t.Fatalf("the question on screen carries %d questions, want 3: %+v", len(q.Questions), q)
	}
	rust := q.Questions[0].Options[1]
	if rust.ID == "" || rust.Label != "Rust" {
		t.Fatalf("an option with no id was not given one: %+v", rust)
	}
	if !q.Questions[0].Options[0].Recommended || q.Questions[2].AllowsOther() || !q.Questions[1].AllowsOther() {
		t.Fatalf("recommended and allow_other were not kept: %+v", q.Questions)
	}
	answers, left, err := q.ResolveAnswers(map[string]string{"language": "go", "config format": "JSON5 please"})
	if err != nil {
		t.Fatal(err)
	}
	answer := Answer{Kind: QuestionAsk, ID: q.ID, Answers: answers, LeftToAgent: left}
	if err := a.ResolveQuestion(answer); err != nil {
		t.Fatal(err)
	}
	text := readAskResult(t, done)
	for _, line := range []string{"\nlanguage: Go\n", "\nconfig format: JSON5 please\n", "\nleft to you: license\n"} {
		if !strings.Contains(text, line) {
			t.Fatalf("the asker's result lacks %q:\n%s", line, text)
		}
	}
	records := a.Decisions()
	if len(records) != 1 || strings.Join(records[0].Labels, "|") != "language: Go|config format: JSON5 please" {
		t.Fatalf("the decision was recorded as %+v", records)
	}
}

// AN ANSWER THE QUESTION CANNOT TAKE IS REFUSED before anything is resolved: an
// unknown question, words where only the options may stand, and a required
// question left blank.
func TestSeveralQuestionAnswersRefuseWhatTheQuestionCannotTake(t *testing.T) {
	_, q, _ := raiseThreeSettings(t)
	for name, given := range map[string]map[string]string{
		"unknown question": {"language": "go", "config format": "toml", "editor": "vim"},
		"words, no other":  {"language": "go", "config format": "toml", "license": "WTFPL"},
		"required blank":   {"language": "go"},
	} {
		if _, _, err := q.ResolveAnswers(given); err == nil {
			t.Fatalf("%s: %v was taken", name, given)
		}
	}
}

// LET AGENT DECIDE on several questions takes each recommended answer and
// leaves the rest to the agent.
func TestSeveralQuestionsDecidedByTheAgentTakeTheRecommendedAnswers(t *testing.T) {
	_, q, _ := raiseThreeSettings(t)
	answers, left := q.RecommendedAnswers()
	if answers["language"] != "Go" || answers["config format"] != "TOML" || len(answers) != 2 {
		t.Fatalf("recommended answers = %v", answers)
	}
	if len(left) != 1 || left[0] != "license" {
		t.Fatalf("left to the agent = %v", left)
	}
}

// ONE QUESTION STILL WORKS: the single form is untouched by the several form.
func TestASingleQuestionAskCarriesNoSeveralQuestions(t *testing.T) {
	a := askTestAgent(t, true)
	go func() { _, _, _ = a.executeAsk(context.Background(), json.RawMessage(askWaiting)) }()
	q := waitForOneQuestion(t, a)
	if len(q.Questions) != 0 || len(q.Options) != 2 {
		t.Fatalf("the single question changed shape: %+v", q)
	}
}
