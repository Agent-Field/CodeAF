package triage

import (
	"strings"
	"testing"
)

// An Ask is a choice: a question with a single ready answer ("Board the
// delayed flight?" → "OK") is not one, any more than a question with none
// (AFI-ARCHITECTURE §14.5). Its needs_you goes with it.
func TestAQuestionWithOneAnswerIsNotAnAsk(t *testing.T) {
	one := `{"kind":"travel","needs_you":true,"importance":1,"topic":{"key":"k","title":"Lisbon trip","match":null},
"facts":[],"question":"Board the later train?","options":["OK"],"recommended":"OK","confidence":0.8}`
	d := run(t, one, cancelMail(), nil, nil)
	if d.Question != "" || len(d.Options) != 0 || d.NeedsYou {
		t.Fatalf("a one-answer question stayed an Ask: %+v", d)
	}
	if !strings.Contains(strings.Join(d.Notes, ";"), "one answer") {
		t.Fatalf("cleared silently: %v", d.Notes)
	}
	two := strings.Replace(one, `"options":["OK"]`, `"options":["OK","Find another"]`, 1)
	if d := run(t, two, cancelMail(), nil, nil); d.Question == "" || !d.NeedsYou {
		t.Fatalf("a two-answer question is an Ask: %+v", d)
	}
}

// A question the model sends while saying nothing needs the person ("Order
// confirmed: anything to change?", needs_you false) contradicts its own
// answer: it is news, so no Ask is opened. The same question with
// needs_you true stays.
func TestAQuestionOnNewsThatNeedsNothingIsNotAnAsk(t *testing.T) {
	news := `{"kind":"travel","needs_you":false,"importance":1,"topic":{"key":"k","title":"Oslo trip","match":null},
"facts":[],"question":"Ferry booked; anything to change?","options":["Nothing","Change the date"],"recommended":"Nothing","closes_on":["Nothing"],"confidence":0.8}`
	d := run(t, news, cancelMail(), nil, nil)
	if d.Question != "" || len(d.Options) != 0 || d.Recommended != "" || len(d.ClosesOn) != 0 {
		t.Fatalf("a question on news stayed an Ask: %+v", d)
	}
	if !strings.Contains(strings.Join(d.Notes, ";"), "needs_you false") {
		t.Fatalf("cleared silently: %v", d.Notes)
	}
	need := strings.Replace(news, `"needs_you":false`, `"needs_you":true`, 1)
	if d := run(t, need, cancelMail(), nil, nil); d.Question == "" || !d.NeedsYou {
		t.Fatalf("a question that needs you was cleared: %+v", d)
	}
}
