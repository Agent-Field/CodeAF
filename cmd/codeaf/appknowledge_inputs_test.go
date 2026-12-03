package main

import "testing"

func TestKnowledgeInputsBySource(t *testing.T) {
	got := appKnowledgeInputs(4, 2, 1)
	if len(got) != 3 || got[0].Source != "chat" || got[0].Count != 4 || got[1].Source != "job" || got[1].Count != 2 || got[2].Source != "imported" || got[2].Count != 1 {
		t.Fatalf("inputs = %+v", got)
	}
}
