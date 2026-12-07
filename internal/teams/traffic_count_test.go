package teams

import "testing"

// Only what one party said to another is a message; starts, stops and events
// are not.
func TestCountMessagesCountsOnlyWhatWasSaid(t *testing.T) {
	dir := t.TempDir()
	// Every line names a from and a to, as AppendTraffic has required since 5cc4bfa83f.
	for _, e := range []Entry{{Kind: KindStart, From: FromManager, To: "a", Text: "brief"}, {Kind: KindYou, From: "you", To: ToManager, Text: "go"},
		{Kind: KindNote, From: "a", To: ToManager, Text: "done"}, {Kind: KindEvent, From: FromSystem, To: ToManager, Text: "finished"}} {
		if err := AppendTraffic(dir, "crew1", e); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := CountMessages(dir, "crew1"); err != nil || n != 2 {
		t.Fatalf("messages = %d (%v), want 2", n, err)
	}
}
