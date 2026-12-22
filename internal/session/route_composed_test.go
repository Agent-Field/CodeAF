package session

import "testing"

// An app can attach task instructions for reference. Even if both judges
// would misread them as an order, a question about that task stays in chat.
func TestRouteSkipsAppContextOnBothSidesOfReply(t *testing.T) {
	completer := &routeCompleter{answer: "This task is about pricing.", verdict: routeYes, ahead: routeAheadYes, aheadConfirm: routeAheadYes}
	agent, _, nodes := routeAgent(t, completer)
	said := "What is this task about Afi"
	_, events, err := agent.SubmitComposed(t.Context(), Submission{
		Text: "<afi-brief>\n" + routeEnumerated + "\n</afi-brief>\n\n" + said, Said: &said,
	})
	if err != nil {
		t.Fatal(err)
	}
	collected := collect(t, events)
	if _, ok := firstOfKind(collected, EventTurnDone); !ok {
		t.Fatal("the conversational answer did not complete")
	}
	if completer.asked() != 0 || completer.preAsked() != 0 || nodes.count() != 0 || routeNotice(collected) != "" {
		t.Fatalf("routed context as work: ahead %d, after %d, tasks %d", completer.preAsked(), completer.asked(), nodes.count())
	}
}
