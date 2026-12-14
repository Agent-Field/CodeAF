package main

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

// A media notice repeats every step and turn on a runner; it is logged once per
// distinct line, and a different model or rung is still logged.
func TestMediaNoticeIsLoggedOncePerLine(t *testing.T) {
	var out bytes.Buffer
	prev, flags := log.Writer(), log.Flags()
	log.SetOutput(&out)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(flags) })

	pin := "media: %s is unavailable: the explicit %s pin cannot %s"
	for range 5 {
		logMediaOnce(pin, "vision", "test/once-model-a", "see")
	}
	logMediaOnce(pin, "vision", "test/once-model-b", "see")
	logMediaOnce("media: the %s %s names %s, which cannot %s — passing over it", "speech", "fallback", "test/once-voice", "speak")

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("want one line per distinct notice (3), got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], "test/once-model-a") || !strings.Contains(lines[1], "test/once-model-b") || !strings.Contains(lines[2], "test/once-voice") {
		t.Fatalf("notices out of order or missing:\n%s", out.String())
	}
}
