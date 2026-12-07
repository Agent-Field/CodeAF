package factory

import "testing"

// A JOB BRANCH PREFIX IS ONE LOWER-CASE SEGMENT THE WORKER CAN FIND AGAIN: it
// is answered with its slash ("fx/"), "" is the factory's default, and a
// prefix git would refuse or a restarted worker could not recognise is refused.
func TestARepoBranchPrefixIsOneSegmentTheWorkerFindsAgain(t *testing.T) {
	for in, want := range map[string]string{"fx": "fx/", "fx/": "fx/", " FX/ ": "fx/", "team-2": "team-2/", "": "", "  ": ""} {
		got, err := RepoBranchPrefix(in)
		if err != nil || got != want {
			t.Fatalf("RepoBranchPrefix(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"/", "a/b", "-fx", "fx-", "f x", "fx..", "fx.lock", "fx@{", "fx~1", "émoji", "a234567890123456789012345678901234"} {
		if got, err := RepoBranchPrefix(bad); err == nil {
			t.Fatalf("RepoBranchPrefix(%q) = %q, want a refusal", bad, got)
		}
	}
}
