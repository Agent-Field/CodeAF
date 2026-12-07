package factory

import "testing"

// An Ask keeps the words it came from and where they were said; an empty
// quote is dropped, and an unknown place or an overlong quote is refused.
func TestAnAskKeepsItsQuotedContext(t *testing.T) {
	a := TaskAsk{Title: "Ship Friday?", Quote: &TaskAskQuote{Text: " Can we ship Friday? ", By: "Maya", Kind: "thread", Name: "Launch page", At: "2026-12-01T09:00:00Z"}}
	if err := checkAsk(&a, "2026-12-01T09:30:00Z"); err != nil || a.Quote == nil || a.Quote.Text != "Can we ship Friday?" {
		t.Fatalf("quote = %+v, err %v", a.Quote, err)
	}
	empty := TaskAsk{Title: "x", Quote: &TaskAskQuote{Kind: "thread"}}
	if err := checkAsk(&empty, "s"); err != nil || empty.Quote != nil {
		t.Fatalf("empty quote kept: %+v %v", empty.Quote, err)
	}
	for _, q := range []TaskAskQuote{{Text: "x", Kind: "rumour"}, {Text: string(make([]byte, TaskAskQuoteMost+1)), Kind: "chat"}, {Text: "x", Kind: "chat", At: "yesterday"}} {
		bad := TaskAsk{Title: "x", Quote: &q}
		if checkAsk(&bad, "s") == nil {
			t.Fatalf("accepted %+v", q)
		}
	}
}
