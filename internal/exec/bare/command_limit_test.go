package bare

import "testing"

// The words a person reads at a Factory step's default ten-minute command
// limit, and at a limit that is not a whole number of minutes.
func TestTimedOutLineNamesTheLimit(t *testing.T) {
	for seconds, want := range map[int]string{
		600: "Timed out after 10 min",
		60:  "Timed out after 1 min",
		90:  "Timed out after 90 s",
		1:   "Timed out after 1 s",
	} {
		if got := TimedOutLine(seconds); got != want {
			t.Errorf("TimedOutLine(%d) = %q, want %q", seconds, got, want)
		}
	}
}
