package voice

import (
	"fmt"
	"strings"
	"testing"
)

func TestLintProseSoundsLikeAChiefOfStaff(t *testing.T) {
	ok := []struct {
		name string
		reg  Register
		text string
	}{
		{"update with a point of view", Update, "Air Canada cancelled your return, so I held a seat on AC342 at 6:05 pm. I'd take it; want me to book?"},
		{"update saying a change once", Update, "Changed: the Northwind call moved from 2:30 PM to 2:00 PM. Nothing else needs you."},
		{"warm brief", Brief, "Morning. Two things need you today: the Uber expense from Tuesday and Rhea's RFP questions, which Rhea wants by Thursday. I filed the hotel receipt and declined the duplicate invite. The refund from Air Canada is still with them; I'll tell you when it lands."},
		{"reply", Reply, "You land at 6:05 pm on AC342. I've put the car on hold for 6:45 and told Dana you'll join dinner late."},
	}
	for _, c := range ok {
		if vs := LintProse(c.text, c.reg, ProseContext{Superseded: []string{"UA902"}}); len(vs) != 0 {
			t.Errorf("%s: want clean, got %v", c.name, vs)
		}
	}
}

func TestLintProseKeepsTheHardRules(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 14; i++ {
		fmt.Fprintf(&b, "Vendor %d sent revised numbers and the totals now match. ", i+1)
	}
	long := b.String()
	cases := []struct {
		name, want string
		reg        Register
		text       string
		ctx        ProseContext
	}{
		{"superseded fact", "V8", Update, "Your flight is UA902 tomorrow.", ProseContext{Superseded: []string{"UA902"}}},
		{"superseded as the from side of a change is fine", "", Update, "Changed: UA902 → AC342.", ProseContext{Superseded: []string{"UA902"}}},
		{"read receipt", "V2", Update, "The RFP is in. Please confirm you've read this.", ProseContext{}},
		{"nag", "V2", Update, "Just checking in on the Uber expense.", ProseContext{}},
		{"update is two sentences at most", "P1", Update, "The RFP is in. Rhea wants answers by Thursday. I drafted three. Want to look?", ProseContext{}},
		{"brief is not a wall of text", "P1", Brief, long, ProseContext{}},
		{"reply is not a wall of text", "P1", Reply, long, ProseContext{}},
		{"reply may run long when asked", "", Reply, long, ProseContext{DetailAsked: true}},
		{"no re-asking an answered question", "P2", Update, "Should I file the Uber expense under travel?", ProseContext{Asked: []string{"File the Uber expense under travel?"}}},
		{"a new question is fine", "", Update, "Want me to book AC342?", ProseContext{Asked: []string{"File the Uber expense under travel?"}}},
		{"a different person is a different question", "", Update, "Set up a first call with Lena?", ProseContext{Asked: []string{"Set up a first call with Priya?"}}},
		{"a different invoice is a different question", "", Update, "Pay Brightline invoice BL-2304 (US$310.00)?", ProseContext{Asked: []string{"Pay Brightline invoice BL-2291 (US$1,240.00)?"}}},
		{"a different handle is a different question", "", Update, "Ask @sam to pick up Kai?", ProseContext{Asked: []string{"Ask @dana to pick up Kai?"}}},
		{"the same invoice asked again is a re-ask", "P2", Update, "Should I pay Brightline invoice BL-2291 now?", ProseContext{Asked: []string{"Pay Brightline invoice BL-2291 (US$1,240.00)?"}}},
		{"the same person asked again is a re-ask", "P2", Update, "Should I set up a first call with Priya?", ProseContext{Asked: []string{"Set up a first call with Priya?"}}},
		{"a person's initial does not end the question", "", Update, "Interview Tove R. this week?", ProseContext{Asked: []string{"Interview Odile M. this week?"}}},
		{"a different document at the same time is a different question", "", Update, "Read the agenda before 11:00 AM?", ProseContext{Asked: []string{"Read the pre-read before 11:00 AM?"}}},
		{"a different thing to bring is a different question", "", Update, "Bring the permit form on Friday?", ProseContext{Asked: []string{"Bring the gym kit on Friday?"}}},
		{"rewording the action is still a re-ask", "P2", Update, "Want me to answer Odile about the lease?", ProseContext{Asked: []string{"Reply to Odile about the lease?"}}},
		{"the folder is the project, never the workspace", "V2", Update, "I put the draft in your workspace.", ProseContext{}},
		{"nor the workspaces", "V2", Update, "Both workspaces have the file now.", ProseContext{}},
		{"Google Workspace is a product's name", "", Update, "Your Google Workspace calendar is connected.", ProseContext{}},
		{"no saying the same thing twice", "P3", Brief, "The refund is with Air Canada. Nothing else moved. The refund is with Air Canada.", ProseContext{}},
	}
	for _, c := range cases {
		if got := proseRules(LintProse(c.text, c.reg, c.ctx)); !strings.Contains(got, c.want) || (c.want == "" && got != "") {
			t.Errorf("%s: want %q, got %q", c.name, c.want, got)
		}
	}
}

func proseRules(vs []Violation) string {
	var r []string
	for _, v := range vs {
		r = append(r, v.Rule)
	}
	return strings.Join(r, ",")
}
