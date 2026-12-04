package provider

import (
	"strings"
	"testing"
)

// THE ANSWER/WORKING SPLIT, PINNED (#225).
//
// One decision, taken with the wire in hand, spent twice: on the events a
// surface draws and on the text the transcript keeps (answer.go). Every want
// here is asked of BOTH — what the observer was handed, and what the response
// accumulated — because the defect the file closes is the two disagreeing.

// splitWire runs one response's channels through a split in wire order and hands
// back what a surface would have drawn and what a transcript would have kept.
// It is the loop in client.go with everything but the split taken out.
type wireDelta struct{ content, reasoning string }

func splitWire(deltas []wireDelta) (drawnAnswer, drawnWorking, kept string) {
	var split answerSplit
	var answer, working, content strings.Builder
	for _, delta := range deltas {
		gotAnswer, gotWorking := split.content(delta.content)
		if gotAnswer != "" {
			answer.WriteString(gotAnswer)
			content.WriteString(gotAnswer)
		}
		working.WriteString(gotWorking)
		working.WriteString(delta.reasoning)
	}
	heldAnswer, heldWorking := split.flush()
	if heldAnswer != "" {
		answer.WriteString(heldAnswer)
		content.WriteString(heldAnswer)
	}
	working.WriteString(heldWorking)
	return answer.String(), working.String(), content.String()
}

// THE ORDINARY WIRE IS UNTOUCHED. An endpoint that splits the channels itself
// gets exactly the two streams it sent, which is the case nearly every call is.
func TestAnEndpointThatSplitsItsOwnChannelsIsLeftAlone(t *testing.T) {
	drawn, working, kept := splitWire([]wireDelta{
		{reasoning: "the user wants "},
		{reasoning: "a definition."},
		{content: "A mutex "},
		{content: "guards one thing."},
	})
	if drawn != "A mutex guards one thing." {
		t.Fatalf("the answer drawn was %q", drawn)
	}
	if working != "the user wants a definition." {
		t.Fatalf("the working drawn was %q", working)
	}
	if kept != drawn {
		t.Fatalf("the transcript kept %q and the surface drew %q", kept, drawn)
	}
}

// WORKING THAT ARRIVED WITH NO ANSWER IS STILL WORKING. It is the shape
// measured against the real router — no content deltas at all and a long
// reasoning — and on 2026-12-04 it was a model that chose to say nothing: Afi,
// given a 👍, deliberated about saying nothing, and the old promotion posted
// that deliberation as its reply. Nothing the model kept to itself is ever
// handed over as the answer.
func TestWorkingThatArrivedWithNoAnswerIsNeverTheAnswer(t *testing.T) {
	drawn, working, kept := splitWire([]wireDelta{
		{reasoning: "The person reacted with a thumbs up. "},
		{reasoning: "I'll respond with an empty message."},
	})
	if drawn != "" || kept != "" {
		t.Fatalf("the working was handed over as the answer: %q / %q", drawn, kept)
	}
	if working != "The person reacted with a thumbs up. I'll respond with an empty message." {
		t.Fatalf("the working drawn was %q", working)
	}
}

// AND A TURN THAT CALLED SOMETHING IS NOT A TURN THAT LOST ITS ANSWER: silence
// beside a tool call stays silence.
func TestAToolCallWithNoWordsBesideItGetsNoAnswer(t *testing.T) {
	drawn, working, kept := splitWire([]wireDelta{
		{reasoning: "I should read the file first."},
	})
	if drawn != "" || kept != "" {
		t.Fatalf("a tool-calling turn was given an answer out of its working: %q / %q", drawn, kept)
	}
	if working != "I should read the file first." {
		t.Fatalf("the working drawn was %q", working)
	}
}

// A `<think>` FENCE IN THE ANSWER CHANNEL IS WORKING, and neither the tag nor
// what it holds reaches the answer. It is what every gateway in front of a raw
// open model produces, and it arrives split across deltas at arbitrary points.
func TestWorkingFencedInTheAnswerChannelIsNeverTheAnswer(t *testing.T) {
	drawn, working, kept := splitWire([]wireDelta{
		{content: "<thi"},
		{content: "nk>let me work "},
		{content: "this out</thi"},
		{content: "nk>\n\nA mutex guards one thing."},
	})
	if drawn != "A mutex guards one thing." {
		t.Fatalf("the answer drawn was %q", drawn)
	}
	if working != "let me work this out" {
		t.Fatalf("the working drawn was %q", working)
	}
	if kept != drawn {
		t.Fatalf("the transcript kept %q and the surface drew %q", kept, drawn)
	}
	if strings.Contains(kept, "<think") {
		t.Fatalf("the tag reached the transcript: %q", kept)
	}
}

// A FENCE THAT NEVER CLOSED HOLDS WORKING TO THE END, and it is read by the
// same rule as working that came on its own field: it is never the answer.
func TestAFenceThatNeverClosedLeavesNoAnswer(t *testing.T) {
	drawn, working, kept := splitWire([]wireDelta{
		{content: "<think>A mutex guards one thing at a time."},
	})
	if drawn != "" || kept != "" {
		t.Fatalf("an unclosed fence's working was handed over as the answer: %q / %q", drawn, kept)
	}
	if working != "A mutex guards one thing at a time." {
		t.Fatalf("the working drawn was %q", working)
	}
}

// AND AN ANSWER THAT TALKS ABOUT THE TAG KEEPS ITS OWN WORDS. The fence may
// only open while nothing has been said; a `<think>` in the fourth paragraph is
// a model answering a question about it, and an answer eaten for quoting a tag
// would be a worse defect than the one this closes.
func TestAnAnswerThatMentionsTheTagIsNotEatenByIt(t *testing.T) {
	drawn, working, _ := splitWire([]wireDelta{
		{content: "Some gateways emit "},
		{content: "<think> and never strip it."},
	})
	if drawn != "Some gateways emit <think> and never strip it." {
		t.Fatalf("the answer lost its own words: %q", drawn)
	}
	if working != "" {
		t.Fatalf("a mentioned tag was read as working: %q", working)
	}
}

// A HALF-SPELLED TAG AT THE END OF A STREAM IS TEXT THE MODEL WROTE. Nothing
// withheld against a fence may be lost to a fence that never arrived.
func TestAHalfSpelledTagAtTheEndOfTheStreamIsGivenBack(t *testing.T) {
	drawn, _, kept := splitWire([]wireDelta{{content: "<thi"}})
	if drawn != "<thi" {
		t.Fatalf("the withheld bytes were dropped: %q", drawn)
	}
	if kept != drawn {
		t.Fatalf("the transcript kept %q and the surface drew %q", kept, drawn)
	}
}

// A RESPONSE THAT SAID NOTHING AND THOUGHT NOTHING IS STILL EMPTY: an endpoint
// that answered with silence is a failed call, and the taxonomy that reads it
// as one must go on being able to.
func TestASilentResponseIsStillSilent(t *testing.T) {
	drawn, working, kept := splitWire(nil)
	if drawn != "" || working != "" || kept != "" {
		t.Fatalf("silence became %q / %q / %q", drawn, working, kept)
	}
}
