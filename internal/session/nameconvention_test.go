package session

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

// A conversation has one name wherever it is drawn, so the terminal's namer and
// the desktop's ask for the same kind of name: 2–4 plain words within the
// desktop's 24 characters, in sentence case and the person's own language.
func TestEveryConversationNamerAsksForTheSameName(t *testing.T) {
	asks := make(chan []ai.Message, 4)
	completer := &scriptedCompleter{steps: oneTurn("the parser is fine")}
	completer.aside = func(messages []ai.Message) (*ai.Response, bool) {
		if !isTitleCall(messages) {
			return nil, false
		}
		asks <- messages
		return textResponse("Tokenizer speed"), true
	}
	agent, _ := titleAgent(t, completer, nil)
	collect(t, mustSubmit(t, agent, "why is the tokenizer slow?"))
	var terminal string
	select {
	case asked := <-asks:
		terminal = messageContentText(asked[1])
	case <-time.After(10 * time.Second):
		t.Fatal("the terminal namer never reached the provider")
	}

	desk := intentSays(1, "Tokenizer speed")
	deskAgent, _ := intentAgent(t, desk, nil)
	submitMessage(t, deskAgent, Submission{Text: "why is the tokenizer slow?"})
	settleNaming(deskAgent)
	desktop := desk.ask(0).request()

	for _, request := range []struct{ who, text string }{{"terminal", terminal}, {"desktop", desktop}} {
		for _, want := range []string{"2–4 plain words", "at most 24 characters", "sentence case", "language they wrote in"} {
			if !strings.Contains(request.text, want) {
				t.Errorf("the %s namer does not ask for %q:\n%s", request.who, want, request.text)
			}
		}
		for _, other := range []string{"lowercase", "5-8 word", "≤8 words"} {
			if strings.Contains(request.text, other) {
				t.Errorf("the %s namer asks for a second convention (%q):\n%s", request.who, other, request.text)
			}
		}
	}
}
