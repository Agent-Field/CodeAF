package factory

import (
	"reflect"
	"strings"
	"testing"
)

// A HOUSE RULE IS ONE LINE: trimmed, said once whatever its case, and never a
// paragraph, a line break or an overlong list, because every step's brief
// quotes it.
func TestHouseRulesAreCleanedAndBounded(t *testing.T) {
	got, err := HouseRules{
		Rules:    []string{"  don't touch auth without checking with me ", "Don't touch auth without checking with me", ""},
		AskFirst: nil,
		Never:    []string{"infra/"},
	}.Clean()
	if err != nil {
		t.Fatal(err)
	}
	want := HouseRules{Rules: []string{"don't touch auth without checking with me"}, AskFirst: []string{}, Never: []string{"infra/"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cleaned to %#v, want %#v", got, want)
	}
	if !(HouseRules{}).Empty() || got.Empty() {
		t.Fatal("Empty misread the lists")
	}
	for name, bad := range map[string]HouseRules{
		"long line":  {Rules: []string{strings.Repeat("x", HouseRuleLongest+1)}},
		"line break": {AskFirst: []string{"touch auth/\nand everything else"}},
		"too many":   {Never: make([]string, 0)},
	} {
		if name == "too many" {
			for i := 0; i <= HouseRulesMost; i++ {
				bad.Never = append(bad.Never, "path"+strings.Repeat("x", i))
			}
		}
		if _, err := bad.Clean(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// THE FACTORY'S ADAPT WORD TIGHTENS A RUN'S EDIT ON ANY MACHINE: a job stamped
// with fixed refuses the plan's reshaping though its repository allows it, and
// a person's own edit is never bound by it.
func TestTheJobsHouseAdaptBindsThePlanButNotThePerson(t *testing.T) {
	it := Item{Kind: KindIssue, State: StateRunning, Stages: DefaultRecipe().Stages, House: &HouseRules{Adapt: AdaptFixed}}
	edit := RunEdit{By: ByPlan, Skip: []string{"review"}}
	if _, _, err := Edit(it, edit, DefaultRecipe(), EditInRun); err == nil {
		t.Fatal("the plan reshaped a job the factory fixed")
	}
	edit.By = ByYou
	if _, _, err := Edit(it, edit, DefaultRecipe(), EditInRun); err != nil {
		t.Fatalf("the person's own edit was refused: %v", err)
	}
	if _, ok := StricterAdapt(AdaptAsk, AdaptFree); ok {
		t.Fatal("ask was loosened to adapt")
	}
	if _, err := (HouseRules{Adapt: "sometimes"}).Clean(); err == nil {
		t.Fatal("a bad adapt word was kept")
	}
}

// THE FACTORY'S DEFAULT APPROVERS ARE BOUNDED: a step name or "*" each, an
// approver word a step could name itself, an empty word dropped (it would say
// nothing), and anything else refused before it is kept.
func TestHouseApproversAreCleanedAndBounded(t *testing.T) {
	got, err := HouseRules{Approvers: map[string]string{" Approve ": " @Release-Owner ", "*": "operator", "review": ""}}.Clean()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"approve": "@release-owner", "*": "operator"}; !reflect.DeepEqual(got.Approvers, want) {
		t.Errorf("approvers %v, want %v", got.Approvers, want)
	}
	if got.Empty() {
		t.Error("rules with approvers read as empty")
	}
	if none, _ := (HouseRules{Approvers: map[string]string{"approve": ""}}).Clean(); none.Approvers != nil {
		t.Errorf("only empty words kept %v", none.Approvers)
	}
	for _, bad := range []map[string]string{
		{"approve": "release owner"},
		{"a": "@x"},
		{"no spaces": "@x"},
		{"-lead": "@x"},
	} {
		if _, err := (HouseRules{Approvers: bad}).Clean(); err == nil {
			t.Errorf("%v was kept", bad)
		}
	}
	many := map[string]string{}
	for i := 0; i <= HouseRulesMost; i++ {
		many["gate"+strings.Repeat("x", i%20)+string(rune('a'+i%26))+string(rune('a'+i/26))] = "@x"
	}
	if _, err := (HouseRules{Approvers: many}).Clean(); err == nil {
		t.Error("an overlong approvers list was kept")
	}
}

// THE MERGE CONDITIONS ARE BOUNDED, and conditions that ask nothing are no
// conditions at all, so the file and the wire never carry an empty object.
func TestHouseMergeConditionsAreBounded(t *testing.T) {
	got, err := HouseRules{Merge: &MergeConditions{}}.Clean()
	if err != nil || got.Merge != nil || !got.Empty() {
		t.Fatalf("empty merge conditions kept: %+v %v", got.Merge, err)
	}
	if got, err = (HouseRules{Merge: &MergeConditions{Approvals: 2}}).Clean(); err != nil || got.Merge == nil || got.Empty() {
		t.Fatalf("merge conditions dropped: %+v %v", got.Merge, err)
	}
	for name, bad := range map[string]MergeConditions{
		"negative":        {Checks: -1},
		"many approvals":  {Approvals: MergeApprovalsMost + 1},
		"many checks":     {Checks: MergeChecksMost + 1},
		"many files":      {MaxFiles: MergeFilesMost + 1},
		"negative files":  {MaxFiles: -2},
		"negative review": {Approvals: -1},
	} {
		bad := bad
		if _, err := (HouseRules{Merge: &bad}).Clean(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
