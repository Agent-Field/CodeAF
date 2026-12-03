package run

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// receiptLine is a synthetic Dot week receipt with its recorded triage.
func receiptLine(merchant, at string) string {
	key := "expense:" + strings.ToLower(merchant)
	return fmt.Sprintf(`{"t":"signal","at":%q,"signal":{"source":"gmail","externalId":"m-rcpt-%s","version":"1","occurredAt":%q,"threadKey":"m-rcpt-%s","actors":["%s <billing@%s.example>"],"subject":"Your %s receipt","body":"Receipt from %s.","headers":{}},"triage":{"kind":"expense","needs_you":false,"noise":false,"importance":0,"topic":{"key":%q,"title":"%s receipt","match":null},"facts":[{"slot":"merchant","value":%q,"confidence":0.9}],"question":null,"options":[],"recommended":null,"watch_ids":[],"reopen":false,"next":null,"confidence":0.9},"label":{"topic_key":%q}}`,
		at, merchant, at, merchant, merchant, strings.ToLower(merchant), merchant, merchant, key, merchant, merchant, key)
}

// THE SCRIPTED PERSON CAN ANSWER THE CHANNEL QUESTION: an answer_ask line
// (here injected through ExtraLines, as the gate does) answers the open
// channel_create Ask, and the next step makes the channel, so the question
// no longer sits in Still open.
func TestReplayScriptedPersonAnswersTheChannelAsk(t *testing.T) {
	fixture := strings.Join([]string{
		receiptLine("Stripe", "2026-11-23T09:12:00-05:00"),
		receiptLine("AWS", "2026-11-24T09:12:00-05:00"),
		receiptLine("Figma", "2026-11-26T09:12:00-05:00"),
		`{"t":"check","at":"2026-11-28T09:00:00-05:00","name":"proposed and aged","expect":{"today_still_open":1}}`,
		`{"t":"check","at":"2026-11-28T19:00:00-05:00","name":"money made, nothing still open","expect":{"collections":["Expenses"],"today_still_open":0}}`,
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "receipts.jsonl")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	toronto, _ := time.LoadLocation("America/Toronto")
	answer := Line{T: LineUser, At: time.Date(2026, 11, 28, 18, 0, 0, 0, toronto), Act: ActAnswerAsk, AskKind: AskChannelCreate, Value: "yes"}
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir(), Loc: toronto, ExtraLines: []Line{answer}})
	if err != nil {
		t.Fatal(err)
	}
	if bad := m.Failed(); len(bad) > 0 {
		t.Fatalf("failed checks: %+v", bad)
	}
	// The proposal's home row speaks the question it just asked: that is
	// asking, not asking again.
	if m.LintViolations != 0 {
		t.Fatalf("lint violations %d, want 0", m.LintViolations)
	}
	if len(m.Channels) != 1 || m.Channels[0] != "money" || len(m.Proposed) != 0 {
		t.Fatalf("channels %v proposed %v, want #money made", m.Channels, m.Proposed)
	}
	for _, c := range m.Checks {
		if strings.Contains(c.Detail, "proposed") {
			t.Fatalf("check %q passed only as a proposal: %s", c.Name, c.Detail)
		}
	}
}

// A LINE KIND THE HARNESS DOES NOT KNOW (the eval's oracle lines, labels it
// does not read) loads and is skipped, never a failure.
func TestReplaySkipsLineKindsItDoesNotKnow(t *testing.T) {
	fixture := receiptLine("Stripe", "2026-11-23T09:12:00-05:00") + "\n" +
		`{"t":"oracle","at":"2026-11-23T10:00:00-05:00","name":"mon","needs_you":[],"threads":{"expense:stripe":{"state":"open"}}}` + "\n" +
		`{"t":"future","at":"2026-11-23T11:00:00-05:00","whatever":[1,2]}` + "\n"
	path := filepath.Join(t.TempDir(), "kinds.jsonl")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir()})
	if err != nil || m.Signals != 1 || m.ThreadsOpened != 1 {
		t.Fatalf("replay %+v %v", m, err)
	}
}
