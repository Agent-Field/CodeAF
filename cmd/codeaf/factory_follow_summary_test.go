package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFollowSummaryChunksCoverWholeInputAndFitQuote(t *testing.T) {
	text := strings.Repeat("文", followSummaryChunkBytes*2) + "Final milestone"
	chunks := splitFollowSummary(text)
	if strings.Join(chunks, "") != text || len(chunks) < 5 {
		t.Fatal("the split lost source bytes or did not exercise combining")
	}
	sent := 0
	prose, model, spent, err := summarizeFollowChunks(chunks, func(input string) (string, string, float64, error) {
		sent++
		if !utf8.ValidString(input) || len(input) > followSummaryChunkBytes {
			t.Fatalf("invalid input for call %d", sent)
		}
		return strings.Repeat("a", followSummaryPartBytes), "fixture/model", followSummaryCost(len(input), 1, 1), nil
	})
	if err != nil || prose == "" || model != "fixture/model" || sent <= len(chunks) || spent != followSummaryTotal(chunks, 1, 1) {
		t.Fatalf("calls %d, route %q, cost %v, error %v", sent, model, spent, err)
	}
}
