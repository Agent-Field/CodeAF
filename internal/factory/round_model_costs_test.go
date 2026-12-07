package factory

import "testing"

// A STEP'S ROUND KEEPS WHAT EACH ANSWERING MODEL COST, added call by call
// beside the round's receipt; a call with no model names nobody, and a step
// kept before round tables were records none.
func TestARoundKeepsWhatEachAnsweringModelCost(t *testing.T) {
	p := Phase{Name: "build"}
	p.RecordRoundSpend(1, .25)
	p.AddRoundModelSpend(1, "deepseek/deepseek-v4.1-flash", .25)
	p.RecordRoundSpend(1, .35)
	p.AddRoundModelSpend(1, "deepseek/deepseek-v4.1-flash", .1)
	p.RecordRoundSpend(2, .5)
	p.AddRoundModelSpend(2, "openai/gpt-x", .3)
	p.AddRoundModelSpend(2, "", .2)
	if got := p.RoundModelCosts[1]["deepseek/deepseek-v4.1-flash"]; got < .3499 || got > .3501 {
		t.Fatalf("round 1 = %v", p.RoundModelCosts)
	}
	if got := p.RoundModelCosts[2]; len(got) != 1 || got["openai/gpt-x"] != .3 {
		t.Fatalf("round 2 = %v", got)
	}

	old := Phase{Name: "build", Result: &StageResult{Spent: 1}}
	old.AddRoundModelSpend(1, "openai/gpt-x", .3)
	if old.RoundModelCosts != nil {
		t.Fatalf("a step without a round table recorded %v", old.RoundModelCosts)
	}
}
