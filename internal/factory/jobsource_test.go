package factory

import "testing"

func TestAJobSaysWhoOrWhatStartedIt(t *testing.T) {
	cases := []struct {
		it   Item
		want JobStarter
	}{
		{Item{Starter: "@Priya", Route: "bugs", Origin: OriginForge, Num: 3}, JobStarter{Kind: "person", Handle: "priya"}},
		{Item{Origin: "agentfield:linear", RunOn: "node.r"}, JobStarter{Kind: "trigger", Name: "linear"}},
		{Item{Route: "bugs", Origin: OriginForge, Num: 3}, JobStarter{Kind: "rule", Name: "bugs"}},
		{Item{Origin: OriginForge, Num: 3}, JobStarter{Kind: "source", Name: "github"}},
	}
	for _, c := range cases {
		if got, ok := JobStartedBy(c.it); !ok || got != c.want {
			t.Errorf("%+v: got %+v %v, want %+v", c.it, got, ok, c.want)
		}
	}
	if _, ok := JobStartedBy(Item{}); ok {
		t.Error("an item with no facts names no starter")
	}
}
