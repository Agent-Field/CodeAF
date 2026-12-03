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
// channel_create Ask, and the next step makes the channel. The question is
// the home chat's (store.HomeAsk): it never becomes a Today row of the
// thread it is anchored on, aged or not.
func TestReplayScriptedPersonAnswersTheChannelAsk(t *testing.T) {
	fixture := strings.Join([]string{
		receiptLine("Stripe", "2026-11-23T09:12:00-05:00"),
		receiptLine("AWS", "2026-11-24T09:12:00-05:00"),
		receiptLine("Figma", "2026-11-26T09:12:00-05:00"),
		`{"t":"check","at":"2026-11-28T09:00:00-05:00","name":"proposed and aged, not a thread row","expect":{"today_still_open":0}}`,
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

// threadLine is a synthetic signal opening a thread of a kind, with its
// recorded triage.
func threadLine(kind, name, at string) string {
	key := kind + ":" + strings.ToLower(name)
	return fmt.Sprintf(`{"t":"signal","at":%q,"signal":{"source":"gmail","externalId":"m-%s","version":"1","occurredAt":%q,"threadKey":"m-%s","actors":["Ops <ops@%s.example>"],"subject":"%s","body":"%s.","headers":{}},"triage":{"kind":%q,"needs_you":false,"noise":false,"importance":1,"topic":{"key":%q,"title":"%s","match":null},"facts":[{"slot":"status","value":"open","confidence":0.9}],"question":null,"options":[],"recommended":null,"watch_ids":[],"reopen":false,"next":null,"confidence":0.9},"label":{"topic_key":%q}}`,
		at, name, at, name, strings.ToLower(name), name, name, kind, key, name, key)
}

// ONE NEW CHANNEL A WEEK COUNTS THE QUESTIONS: a proposal is how Afi opens a
// channel, so while one is unanswered (or after a "no") no second area is
// proposed within ChannelEarnEvery.
func TestAtMostOneChannelProposalAWeek(t *testing.T) {
	fixture := strings.Join([]string{
		receiptLine("Stripe", "2026-11-23T09:12:00-05:00"),
		receiptLine("AWS", "2026-11-23T10:12:00-05:00"),
		receiptLine("Figma", "2026-11-23T11:12:00-05:00"),
		threadLine("incident", "Queue", "2026-11-24T09:00:00-05:00"),
		threadLine("incident", "Search", "2026-11-24T10:00:00-05:00"),
		threadLine("incident", "Billing", "2026-11-24T11:00:00-05:00"),
		threadLine("incident", "Ingest", "2026-11-25T11:00:00-05:00"),
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "two-areas.jsonl")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	toronto, _ := time.LoadLocation("America/Toronto")
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir(), Loc: toronto})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Proposed) != 1 {
		t.Fatalf("proposed %v in two days, want one", m.Proposed)
	}
}

// A THREAD PAST ITS EXPIRY IS NOT AREA HISTORY: earning counts open and
// resolved threads, and one whose expiry passed is expired even before the
// sweep at the end of the step moves it.
func TestAnExpiredThreadDoesNotEarnAChannel(t *testing.T) {
	gone := strings.Replace(threadLine("incident", "Queue", "2026-11-24T09:00:00-05:00"),
		`"importance":1,`, `"importance":1,"expires":"2026-11-24T10:45:00-05:00",`, 1)
	fixture := strings.Join([]string{
		gone,
		threadLine("incident", "Search", "2026-11-24T10:30:00-05:00"),
		threadLine("incident", "Billing", "2026-11-24T11:00:00-05:00"),
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "expired.jsonl")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	toronto, _ := time.LoadLocation("America/Toronto")
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir(), Loc: toronto})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Proposed) != 0 || len(m.Channels) != 0 {
		t.Fatalf("an expired thread earned a channel: proposed %v channels %v", m.Proposed, m.Channels)
	}
}

// THE WEEK RUNS FROM THE QUESTION: a yes that came an hour later does not
// push the next proposal back by that hour.
func TestTheChannelWeekRunsFromTheQuestion(t *testing.T) {
	fixture := strings.Join([]string{
		receiptLine("Stripe", "2026-11-23T09:12:00-05:00"),
		receiptLine("AWS", "2026-11-23T10:12:00-05:00"),
		receiptLine("Figma", "2026-11-23T11:12:00-05:00"),
		threadLine("incident", "Queue", "2026-11-29T09:00:00-05:00"),
		threadLine("incident", "Search", "2026-11-29T10:00:00-05:00"),
		threadLine("incident", "Billing", "2026-11-30T11:30:00-05:00"),
		`{"t":"check","at":"2026-11-30T11:35:00-05:00","name":"code proposed a week after money was asked","expect":{"collections":["code"]}}`,
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "week.jsonl")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	toronto, _ := time.LoadLocation("America/Toronto")
	yes := Line{T: LineUser, At: time.Date(2026, 11, 23, 12, 30, 0, 0, toronto), Act: ActAnswerAsk, AskKind: AskChannelCreate, Value: "yes"}
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir(), Loc: toronto, ExtraLines: []Line{yes}})
	if err != nil {
		t.Fatal(err)
	}
	if bad := m.Failed(); len(bad) > 0 {
		t.Fatalf("failed checks: %+v (channels %v proposed %v)", bad, m.Channels, m.Proposed)
	}
}
