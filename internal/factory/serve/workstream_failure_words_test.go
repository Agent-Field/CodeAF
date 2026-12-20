package serve

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every sentence the session and provider end a turn on that names a terminal
// door reads, after appFailureWords, with none of them (walkthrough #56).
func TestAppFailureWordsLeaveNoTerminalDoor(t *testing.T) {
	doors := regexp.MustCompile(`/model\b|/compact\b|models\.fallbacks`)
	joined := regexp.MustCompile(`"\s*\+\s*"`)
	literal := regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"`)
	checked := 0
	for _, path := range []string{"../../session/loop.go", "../../provider/endpoints.go"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var code []string
		for _, line := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "//") {
				code = append(code, line)
			}
		}
		src := joined.ReplaceAllString(strings.Join(code, "\n"), "")
		for _, lit := range literal.FindAllString(src, -1) {
			if !doors.MatchString(lit) {
				continue
			}
			checked++
			if got := appFailureWords(lit); doors.MatchString(got) {
				t.Errorf("%s: %s\nreads in the app as %s", path, lit, got)
			}
		}
	}
	if checked < 6 {
		t.Fatalf("found %d sentences naming a terminal door; the sources moved, so point this test at them", checked)
	}
}

func TestAppFailureWordsSayRetry(t *testing.T) {
	got := appFailureWords("the model stopped answering, three times. a different model may answer — /model, or set models.fallbacks so this can move on its own")
	if want := "the model stopped answering, three times. retry it with a different model"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	got = appFailureWords("refused: Sonnet was asked twice, and Haiku could not finish it either. /model to pick another one yourself")
	if want := "refused: Sonnet was asked twice, and Haiku could not finish it either. Retry it with a different model"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
