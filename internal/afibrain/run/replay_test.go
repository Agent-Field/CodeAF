package run

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
)

// slice is three Dot week signals: a newsletter, the booking, and its
// same-day cancellation (whose recorded match is the booking's KEY), plus
// the checks that apply to them.
const slice = `{"t": "signal", "at": "2026-11-24T09:00:00-05:00", "signal": {"source": "gmail", "externalId": "m-ac-confirm", "version": "1", "occurredAt": "2026-11-24T09:00:00-05:00", "threadKey": "t-ac", "actors": ["Air Canada <confirmation@aircanada.example>"], "subject": "Your Air Canada booking confirmation · QXZ7KP", "body": "Booking reference QXZ7KP. Outbound Sun 29 Nov, departs 2:57 PM.", "headers": {}}, "triage": {"kind": "travel", "needs_you": false, "noise": false, "importance": 1, "deadline": null, "expires": null, "commitment": null, "topic": {"key": "booking:QXZ7KP", "title": "Boston trip", "match": null}, "facts": [{"slot": "booking", "value": "QXZ7KP", "confidence": 0.9}, {"slot": "outbound", "value": "AC Sun 29 Nov 2:57 PM YYZ→EWR", "valid_to": "2026-11-29T21:00:00-05:00", "confidence": 0.9}, {"slot": "status", "value": "confirmed", "confidence": 0.9}], "question": null, "options": [], "recommended": null, "watch_ids": [], "reopen": false, "next": null, "confidence": 0.9}, "label": {"topic_key": "booking:QXZ7KP", "needs_you": false}}
{"t": "signal", "at": "2026-11-24T10:00:00-05:00", "signal": {"source": "gmail", "externalId": "m-news-0", "version": "1", "occurredAt": "2026-11-24T10:00:00-05:00", "threadKey": "m-news-0", "actors": ["The Batch <news@the.example>"], "subject": "The Batch: issue 1000", "body": "Today's links and stories.", "headers": {"List-Unsubscribe": "<mailto:unsub@x.example>", "Precedence": "bulk"}}, "triage": null, "label": {"rules_drop": true}}
{"t": "signal", "at": "2026-11-29T11:54:00-05:00", "signal": {"source": "gmail", "externalId": "m-ac-cancel", "version": "1", "occurredAt": "2026-11-29T11:54:00-05:00", "threadKey": "t-ac", "actors": ["Air Canada <info@aircanada.example>"], "subject": "Your booking QXZ7KP has been cancelled", "body": "Your booking QXZ7KP was cancelled. A refund of C$640.28 will be issued.", "headers": {}}, "triage": {"kind": "travel", "needs_you": true, "noise": false, "importance": 3, "deadline": "2026-11-29T16:20:00-05:00", "expires": null, "commitment": null, "topic": {"key": "booking:QXZ7KP", "title": "Boston trip", "match": "booking:QXZ7KP"}, "facts": [{"slot": "status", "value": "cancelled", "confidence": 0.9}, {"slot": "outbound", "value": "cancelled · rebook needed", "valid_to": "2026-11-29T21:00:00-05:00", "confidence": 0.9}], "question": "Rebook on AC342 at 4:20 PM?", "options": ["Rebook AC342", "Other options"], "recommended": "Rebook AC342", "watch_ids": [], "reopen": false, "next": null, "confidence": 0.9}, "label": {"topic_key": "booking:QXZ7KP", "needs_you": true, "ask_needed": true, "time_critical": true, "ping_ok": true}}
{"t": "check", "at": "2026-11-29T12:00:00-05:00", "name": "cancellation pinged once", "expect": {"pings_max_total": 1}}
{"t": "check", "at": "2026-11-29T12:00:00-05:00", "name": "cancel superseded status", "expect": {"topic_key": "booking:QXZ7KP", "slot": "status", "current_contains": "cancelled", "superseded_contains": "confirmed", "superseded_leaks": 0, "lint_violations": 0}}
`

func TestReplaySlice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "slice.jsonl")
	if err := os.WriteFile(path, []byte(slice), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := RunReplay(context.Background(), path, filepath.Join(t.TempDir(), "none.cassette.jsonl"), ReplayOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if bad := m.Failed(); len(bad) > 0 {
		t.Fatalf("failed checks: %+v", bad)
	}
	if m.Signals != 3 || m.Dropped != 1 || m.Triaged != 2 || m.ThreadsOpened != 1 || m.RulesLeaks != 0 {
		t.Fatalf("metrics = %+v", m)
	}
	// Every text Afi spoke is kept with its time and thread, and passes the
	// chief-of-staff prose lint.
	kinds := map[string]int{}
	for _, tx := range m.Texts {
		kinds[tx.Kind]++
		if tx.ThreadID == "" || tx.At.IsZero() || tx.Text == "" {
			t.Fatalf("spoken text without its thread or time: %+v", tx)
		}
		if vs := voice.LintProse(tx.Text, voice.Update, voice.ProseContext{}); len(vs) > 0 {
			t.Fatalf("%q fails the prose lint: %v", tx.Text, vs)
		}
	}
	if kinds[TextLeadIn] != 1 || kinds[TextPost] < 2 || kinds[TextAsk] != 1 {
		t.Fatalf("spoken texts by kind = %v, want the lead-in, the posts and the ask", kinds)
	}
	if m.Pings != 1 || m.HomeRows != 1 || m.SupersededLeaks != 0 || m.SpendUSD <= 0 || m.AskPrecision != 1 {
		t.Fatalf("metrics = %+v, want the cancellation's one ping and row", m)
	}
}

// TestDotWeekGate is the end-wave replay gate over the whole Dot week. It
// runs only with AFI_REPLAY_GATE=1. The fixture is the eval package's
// scenario (eval/testdata/scenarios/dot-week.jsonl, synthetic) unless
// AFI_REPLAY_FIXTURE names another; AFI_REPLAY_CASSETTE names the
// triage cassette (default: dot-week.cassette.jsonl beside the fixture; when
// missing, the fixture's recorded answers are the cassette).
//
// The fixture predates the channel_create Ask (option C asks before it
// makes #money), so the gate scripts the person's yes on Wednesday evening
// through ExtraLines; day 3 then has #money and Still open holds only Uber.
func TestDotWeekGate(t *testing.T) {
	if os.Getenv("AFI_REPLAY_GATE") != "1" {
		t.Skip("end-wave gate: set AFI_REPLAY_GATE=1 (AFI_REPLAY_FIXTURE overrides the eval scenario)")
	}
	path := os.Getenv("AFI_REPLAY_FIXTURE")
	if path == "" {
		path = filepath.Join("..", "eval", "testdata", "scenarios", "dot-week.jsonl")
	}
	cassette := os.Getenv("AFI_REPLAY_CASSETTE")
	if cassette == "" {
		cassette = strings.TrimSuffix(path, ".jsonl") + ".cassette.jsonl"
	}
	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	yes := Line{T: LineUser, At: time.Date(2026, 12, 2, 18, 0, 0, 0, toronto), Act: ActAnswerAsk, AskKind: AskChannelCreate, Value: "yes"}
	m, err := RunReplay(context.Background(), path, cassette, ReplayOptions{Dir: t.TempDir(), Loc: toronto, ExtraLines: []Line{yes}})
	if err != nil {
		t.Fatal(err)
	}
	words, most := 0, 0
	for _, tx := range m.Texts {
		n := len(strings.Fields(tx.Text))
		words += n
		most = max(most, n)
	}
	mean := 0.0
	if len(m.Texts) > 0 {
		mean = float64(words) / float64(len(m.Texts))
	}
	t.Logf("signals %d dropped %d triaged %d threads %d home rows %d pings %d (max/day %d) spend $%.4f",
		m.Signals, m.Dropped, m.Triaged, m.ThreadsOpened, m.HomeRows, m.Pings, m.PingsMaxDay, m.SpendUSD)
	t.Logf("leaks: superseded %d rules %d no-topic %d redact %d; lint %d nags %d; ask precision %.2f (%d/%d); channels %v proposed %v",
		m.SupersededLeaks, m.RulesLeaks, m.NoTopicLeaks, m.RedactLeaks, m.LintViolations, m.Nags, m.AskPrecision, m.AsksNeeded, m.AsksOpened, m.Channels, m.Proposed)
	t.Logf("words: %d texts, %d words, mean %.1f, longest %d", len(m.Texts), words, mean, most)
	for _, c := range m.Checks {
		t.Logf("check %-30s pass=%v %s", c.Name, c.Pass, c.Detail)
	}
	if !contains(m.Channels, "money") || len(m.Proposed) != 0 {
		t.Errorf("channels %v proposed %v, want #money made after the yes", m.Channels, m.Proposed)
	}
	if m.Signals != 316 || m.Dropped != 280 || m.Pings != 1 || m.SupersededLeaks != 0 || m.RulesLeaks != 0 ||
		m.NoTopicLeaks != 0 || m.RedactLeaks != 0 || m.LintViolations != 0 || m.Nags != 0 || len(m.Failed()) > 0 {
		t.Fatalf("dot week gate failed: %+v", m.Failed())
	}
}
