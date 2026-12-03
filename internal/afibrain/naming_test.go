package afibrain

import "testing"

func TestChannelName(t *testing.T) {
	for in, want := range map[string]string{"#Travel": "travel", "hiring": "hiring", "q3-deals": "", "dana 2026": "", "x": "", "AI news": "", " money ": "money"} {
		if got := ChannelName(in); got != want {
			t.Errorf("ChannelName(%q) = %q, want %q", in, got, want)
		}
	}
	if UniqueChannelName("travel", []string{"money", "travel"}) != "" {
		t.Error("duplicate name accepted")
	}
	if !IsStarter("hiring") || IsStarter("deals") {
		t.Error("starter vocabulary wrong")
	}
}
