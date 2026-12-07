package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
)

const sliceOracle = `{"t": "oracle", "at": "2026-11-29T12:00:00-05:00", "name": "sun: the cancellation", "needs_you": ["booking:QXZ7KP"], "moving": [], "must_not_show": [], "ping_ok": ["m-ac-cancel"], "channels": [], "threads": {"booking:QXZ7KP": {"state": "waiting_you", "slots": {"status": "cancelled"}}}}
`

// RunReplay fills an eval.Run: a checkpoint per step and one per oracle,
// the ping with its signal and step, where each signal landed, the asks,
// the spend by day, the recorded model and what Afi said.
func TestRunReplayFillsAnEvalRun(t *testing.T) {
	t.Run("unpriced", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "slice.jsonl")
		if err := os.WriteFile(path, []byte(slice+sliceOracle), 0o600); err != nil {
			t.Fatal(err)
		}
		// With no rates the recorded answers are a recording: named so, and free.
		var run eval.Run
		if _, err := RunReplay(context.Background(), path, filepath.Join(dir, "none.jsonl"), ReplayOptions{Dir: t.TempDir(), Eval: &run}); err != nil {
			t.Fatal(err)
		}
		if run.Model != triage.RecordedModel || run.SpendUSD != 0 {
			t.Fatalf("an unpriced replay reports model %q spend %v, want recorded and nothing", run.Model, run.SpendUSD)
		}
		// Rates that do not price a call refuse the replay.
		bad := triage.Rates{Model: "vendor/model-a"}
		if _, err := RunReplay(context.Background(), path, "", ReplayOptions{Dir: t.TempDir(), Rates: bad}); !errors.Is(err, triage.ErrUnpriced) {
			t.Fatalf("a replay at unknown rates: %v", err)
		}
	})
	dir := t.TempDir()
	path := filepath.Join(dir, "slice.jsonl")
	if err := os.WriteFile(path, []byte(slice+sliceOracle), 0o600); err != nil {
		t.Fatal(err)
	}
	var run eval.Run
	m, err := RunReplay(context.Background(), path, filepath.Join(dir, "none.jsonl"), ReplayOptions{Dir: t.TempDir(), Eval: &run, Rates: testRates})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Failed()) > 0 {
		t.Fatalf("checks: %+v", m.Failed())
	}
	named := 0
	for _, cp := range run.Checkpoints {
		if cp.Name == "sun: the cancellation" {
			named++
			if len(cp.Today.NeedsYou) != 1 || len(cp.Threads) != 1 || cp.Step == 0 {
				t.Fatalf("oracle checkpoint = %+v", cp)
			}
		}
	}
	if named != 1 || len(run.Checkpoints) < 4 {
		t.Fatalf("checkpoints: %d named, %d in all; want one per oracle plus one per step", named, len(run.Checkpoints))
	}
	if len(run.Pings) != 1 || run.Pings[0].SignalID != "m-ac-cancel" || run.Pings[0].ThreadID == "" || run.Pings[0].Step != run.SignalStep["m-ac-cancel"] {
		t.Fatalf("pings %+v, signal steps %v", run.Pings, run.SignalStep)
	}
	if a, b := run.SignalThread["m-ac-confirm"], run.SignalThread["m-ac-cancel"]; a == "" || a != b || run.ThreadIDs["booking:QXZ7KP"] != a {
		t.Fatalf("signal threads %v, thread ids %v", run.SignalThread, run.ThreadIDs)
	}
	if _, ok := run.SignalThread["m-news-0"]; ok {
		t.Fatal("a dropped newsletter landed in a thread")
	}
	if run.Model != testRates.Model || run.SpendUSD <= 0 || len(run.SpendByDay) == 0 || run.CapUSD != DefaultCapUSD {
		t.Fatalf("model %q spend %v by day %v cap %v", run.Model, run.SpendUSD, run.SpendByDay, run.CapUSD)
	}
	if len(run.Asks) != 1 || run.Asks[0].Shown != 1 || len(run.Spoken) == 0 {
		t.Fatalf("asks %+v spoken %d", run.Asks, len(run.Spoken))
	}
	sc, err := eval.LoadScenario(path)
	if err != nil {
		t.Fatal(err)
	}
	run.Scenario = sc
	if vs := eval.Invariants(run); len(vs) > 0 {
		t.Fatalf("invariants: %v", vs)
	}
	prose := eval.Prose(run)
	var lead bool
	for _, p := range prose {
		lead = lead || p.Register == eval.RegUpdate && strings.Contains(p.Text, "Boston trip")
	}
	if !lead {
		t.Fatalf("prose %+v, want the home row's lead-in", prose)
	}
}

// The scripted person can dismiss a thread and accept a channel proposal.
func TestReplayPlaysDismissAndAcceptChannel(t *testing.T) {
	g := newRig(t)
	for _, n := range []string{"Stripe", "AWS", "Figma"} {
		g.model.answers[n+" receipt"] = receiptJSON(n)
	}
	g.receipts("Stripe", "AWS", "Figma")
	g.step()
	h := &replay{st: g.st, svc: g.r.d.Topics, b: newReplayBrain(g.st, func() time.Time { return g.now }, toronto, testRates.Model)}
	ctx := context.Background()
	if err := h.user(ctx, Line{T: LineUser, At: g.now, Act: ActAcceptChannel, Value: "money"}, g.now); err != nil {
		t.Fatal(err)
	}
	g.step()
	money, err := g.st.FindChannelByName(ctx, ab.ScopePersonal, "money")
	if err != nil {
		t.Fatalf("accept_channel made no #money: %v", err)
	}
	if err := h.user(ctx, Line{T: LineUser, At: g.now, Act: ActDismiss, TopicKey: "expense:aws"}, g.now); err != nil {
		t.Fatal(err)
	}
	aws, err := g.st.LatestByKey(ctx, ab.ScopePersonal, "expense:aws")
	if err != nil || aws.State != ab.StateDismissed || aws.Channel != money.ID {
		t.Fatalf("aws = %s in %q (%v), want dismissed in #money", aws.State, aws.Channel, err)
	}
}
