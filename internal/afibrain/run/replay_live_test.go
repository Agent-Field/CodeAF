package run

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
)

// liveFake stands in for a live model: it answers from the request alone
// (never from the fixture's recorded triage) and reports the model it was
// asked for.
type liveFake struct {
	mu    sync.Mutex
	calls int
	users []string
}

func (f *liveFake) Rates(context.Context) (triage.Rates, error) {
	return triage.Rates{Model: "vendor/live-a", InPerM: 0.1, OutPerM: 0.4}, nil
}

func (f *liveFake) Complete(_ context.Context, req triage.StructuredRequest) ([]byte, triage.Usage, error) {
	f.mu.Lock()
	f.calls++
	f.users = append(f.users, req.User)
	f.mu.Unlock()
	// A live model keys the case its own way and names a match that is no
	// open topic's id.
	var match any
	if _, rest, ok := strings.Cut(req.User, "- id: "); ok {
		match, _, _ = strings.Cut(rest, " |") // the open topic it was shown
	}
	ans := map[string]any{"kind": "travel", "needs_you": false, "noise": false, "importance": 1,
		"topic": map[string]any{"key": "QXZ7KP", "title": "Trip", "match": match},
		"facts": []any{map[string]any{"slot": "booking", "value": "QXZ7KP", "confidence": 0.9}}, "confidence": 0.9}
	raw, _ := json.Marshal(ans)
	return raw, triage.Usage{Model: "vendor/live-a", InTokens: 100, OutTokens: 50, CostUSD: 0.0001}, nil
}

// A live replay triages every kept signal on the live model, never on the
// fixture's recorded answers, and hands its answers to disposal as they
// came: the model's own key stays the thread's key.
func TestLiveReplayTriagesOnTheModelRaw(t *testing.T) {
	path := filepath.Join(t.TempDir(), "slice.jsonl")
	if err := os.WriteFile(path, []byte(slice), 0o600); err != nil {
		t.Fatal(err)
	}
	live := &liveFake{}
	export := filepath.Join(t.TempDir(), "live.jsonl")
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir(), Live: live, LiveExport: export})
	if err != nil {
		t.Fatal(err)
	}
	if live.calls != 2 || m.Triaged != 2 || m.Dropped != 1 || m.RulesLeaks != 0 {
		t.Fatalf("calls %d, metrics %+v; want the two kept signals triaged live", live.calls, m)
	}
	if m.ThreadsOpened != 1 || m.SpendUSD <= 0 {
		t.Fatalf("metrics %+v; want one thread under the model's own key, and its spend", m)
	}
	for _, u := range live.users {
		if strings.Contains(u, "booking:QXZ7KP") {
			t.Fatalf("the fixture's recorded key reached the live model:\n%s", u)
		}
	}
	// The export is the fixture with the live answers in place of the
	// recorded ones, a match by id rewritten to its topic's key, so a
	// recorded replay of it lands where the live run did.
	lines, err := LoadLines(export)
	if err != nil {
		t.Fatal(err)
	}
	var matches []any
	for _, l := range lines {
		if l.T == LineSignal && len(l.Triage) > 0 && string(l.Triage) != "null" {
			var a map[string]map[string]any
			_ = json.Unmarshal(l.Triage, &a)
			matches = append(matches, a["topic"]["match"])
		}
	}
	if len(matches) != 2 || matches[0] != nil || matches[1] != "QXZ7KP" {
		t.Fatalf("exported matches %v, want none then the thread's own key", matches)
	}
	again, err := RunReplay(context.Background(), export, "", ReplayOptions{Dir: t.TempDir(), Rates: testRates})
	if err != nil || again.ThreadsOpened != 1 {
		t.Fatalf("recorded replay of the export: %+v %v", again, err)
	}
}

// A person answers the case they see, whatever key the model gave its
// thread: the act finds the thread through the signals of its case. An act
// whose case has no thread at all is reported, never a silent no-op.
func TestAnActFindsItsThreadThroughItsCasesSignals(t *testing.T) {
	// The recorded triage keys the case its own way, as a live model does.
	fixture := strings.ReplaceAll(slice, `"key": "booking:QXZ7KP", "title": "Boston trip", "match": null`, `"key": "QXZ7KP", "title": "Boston trip", "match": null`)
	fixture = strings.ReplaceAll(fixture, `"match": "booking:QXZ7KP"`, `"match": "QXZ7KP"`)
	fixture += `{"t": "user", "at": "2026-11-29T12:05:00-05:00", "act": "answer", "topic_key": "booking:QXZ7KP", "value": "Rebook AC342"}
{"t": "user", "at": "2026-11-29T12:06:00-05:00", "act": "dismiss", "topic_key": "talk:nowhere"}
`
	path := filepath.Join(t.TempDir(), "keyed.jsonl")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: dir, Rates: testRates})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Unplayed) != 1 || !strings.Contains(m.Unplayed[0], "talk:nowhere") {
		t.Fatalf("unplayed %v, want only the act on a case with no thread", m.Unplayed)
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	th, err := st.LatestByKey(context.Background(), replayScope, "QXZ7KP")
	if err != nil {
		t.Fatal(err)
	}
	asks, err := st.AsksOf(context.Background(), replayScope, th.ID)
	if err != nil || len(asks) != 1 || asks[0].AnsweredAt == nil || asks[0].Answer != "Rebook AC342" {
		t.Fatalf("asks %+v %v; want the rebook question answered", asks, err)
	}
}

// A channel act that finds nothing to act on is reported like any other
// act, never a silent no-op: a rename of a channel never earned, a move into
// one, and a yes to a proposal never made.
func TestAChannelActThatFindsNothingIsReported(t *testing.T) {
	fixture := slice + `{"t": "user", "at": "2026-11-29T12:05:00-05:00", "act": "rename_channel", "channel": "nowhere", "value": "elsewhere"}
{"t": "user", "at": "2026-11-29T12:06:00-05:00", "act": "move_thread", "topic_key": "booking:QXZ7KP", "value": "nowhere"}
{"t": "user", "at": "2026-11-29T12:07:00-05:00", "act": "accept_channel", "value": "nowhere"}
`
	path := filepath.Join(t.TempDir(), "acts.jsonl")
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir(), Rates: testRates})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Unplayed) != 3 {
		t.Fatalf("unplayed %v, want the rename, the move and the yes", m.Unplayed)
	}
	for i, act := range []string{"rename_channel", "move_thread", "accept_channel"} {
		if !strings.Contains(m.Unplayed[i], act) {
			t.Fatalf("unplayed[%d] = %q, want %s", i, m.Unplayed[i], act)
		}
	}
}
