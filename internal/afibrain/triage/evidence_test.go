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
