package eval

import (
	"encoding/json"
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func TestReportHasTheJudgeSetupTheMetricTableAndEveryFailingMoment(t *testing.T) {
	good := cleanRun(t)
	bad := cleanRun(t)
	bad.Index = 1
	bad.Checkpoints[0].Today.NeedsYou = nil // misses the cancelled trip
	bad.Checkpoints[1].Today.Moving[0].Fact = []ab.Segment{ab.T("Outbound AC 7xx Sun 29 Nov 2:57 PM")}
	bad.SignalThread["m-noise"] = "t9"
	bad.Checkpoints[1].Today.NeedsYou = append(bad.Checkpoints[1].Today.NeedsYou, row("t9", ab.T("Sale")))
	jr := JudgeRun{Run: 0, Setup: mustJudge(t, nil, 5).Setup(),
		Checkpoints: []JudgedCheckpoint{{Name: "cancel", Result: JudgeResult{Missed: []string{"the refund"}, Voice: 4, Trust: 3}}},
		Tone:        []ToneResult{{Register: RegBrief, Text: "I rebooked you.", Mean: 4.2}},
		Pairwise:    []PairwiseResult{{Kind: PairBaseline, AfiSide: "B", Winner: "B", AfiWins: true}},
		Calls:       []JudgeCall{{Key: "checkpoint:cancel", ServedModel: testJudgeConfig.Model, CostUSD: 0.0021}},
		CostUSD:     0.0021}
	md := Report([]Run{good, bad}, jr)
	for _, want := range []string{
		"model `vendor/judge-a`", "temperature 0", "seed 5", "blinded", "shuffled", "separate judge prompt",
		"`vendor/model-a`", "$1/M input", "| needs-you recall | 0.75 | 0.50 | 0.50 |",
		"$ per simulated day", "run 1: FAIL", "run 0: PASS",
		"cancel: missed trip [m-book, m-cancel, m-rebook]", "needs-you row not wanted: id:t9 [m-noise]", "superseded_leak", "the refund",
		"checkpoint:cancel", "served `vendor/judge-a`",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if strings.Contains(md, "Warning") {
		t.Error("the owner-approved judge carries no warning")
	}
	if t.Failed() {
		t.Log(md)
	}
}

// A run on recorded answers says its spend was never priced.
func TestReportSaysWhenSpendIsUnpriced(t *testing.T) {
	r := cleanRun(t)
	if md := Report([]Run{r}); strings.Contains(md, "unpriced") {
		t.Fatal("a priced run is called unpriced")
	}
	r.Model, r.SpendUSD = "recorded", 0
	if md := Report([]Run{r}); !strings.Contains(md, "Afi spend: unpriced") {
		t.Fatalf("an unpriced run is not flagged:\n%s", md)
	}
}

// The warning compares the judge with the configured owner-approved judge.
func TestReportWarnsWhenTheJudgeIsNotTheConfiguredApprovedOne(t *testing.T) {
	for approved, want := range map[string]string{
		"vendor/judge-b": "not the owner's `vendor/judge-b`",
		"":               "no owner-approved judge was configured",
	} {
		cfg := testJudgeConfig
		cfg.ApprovedModel = approved
		j, err := NewJudge(nil, cfg, 1)
		if err != nil {
			t.Fatal(err)
		}
		md := Report([]Run{cleanRun(t)}, JudgeRun{Setup: j.Setup()})
		if !strings.Contains(md, want) {
			t.Errorf("approved %q: report lacks %q", approved, want)
		}
	}
}

func TestBundleIsWhatRunsJSONHolds(t *testing.T) {
	b := Score([]Run{cleanRun(t)})
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"scores"`, `"violations"`, `"gate"`, `"runs"`, `"model":"vendor/model-a"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("runs.json lacks %s", want)
		}
	}
}
