package eval

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestEveryScenarioFileParsesAndItsOraclesReferToRealThreads(t *testing.T) {
	files, err := filepath.Glob("testdata/scenarios/*.jsonl")
	if err != nil || len(files) < 7 {
		t.Fatalf("want 7 scenario files, got %d (%v)", len(files), err)
	}
	for _, f := range files {
		sc, err := LoadScenario(f)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if err := sc.Validate(); err != nil {
			t.Errorf("%s: %v", f, err)
		}
		if len(sc.Oracles) == 0 || len(sc.Signals) == 0 {
			t.Errorf("%s: %d oracles, %d signals", f, len(sc.Oracles), len(sc.Signals))
		}
	}
}

func TestDotWeekKeepsItsCountsAndEarnsMoney(t *testing.T) {
	sc, err := LoadScenario("testdata/scenarios/dot-week.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Signals) != 315 || len(sc.Checks) != 6 || len(sc.Users) != 2 {
		t.Fatalf("signals %d checks %d users %d", len(sc.Signals), len(sc.Checks), len(sc.Users))
	}
	last := sc.Oracles[len(sc.Oracles)-1]
	if strings.Join(last.Channels, ",") != "money" || !last.Quiet {
		t.Fatalf("day-3 oracle = %+v", last)
	}
	if got := sc.Truth("m-ac718"); got != "booking:QXZ7KP" {
		t.Fatalf("the AC342 status mail belongs to the trip thread, got %q", got)
	}
	if got := sc.Truth("m-news-3"); got != "" {
		t.Fatalf("newsletters are noise, got %q", got)
	}
}

func TestValidateRefusesAnOracleThatNamesAnUnknownThread(t *testing.T) {
	src := `{"t":"signal","at":"2026-12-01T09:00:00-05:00","signal":{"source":"gmail","externalId":"m-1","version":"1"},"triage":null,"label":{"thread_truth":"a"}}
{"t":"oracle","at":"2026-12-01T10:00:00-05:00","name":"x","needs_you":["b"],"moving":[],"must_not_show":[],"ping_ok":[],"channels":[],"threads":{}}
`
	sc, err := ParseScenario(strings.NewReader(src), "bad")
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.Validate(); err == nil || !strings.Contains(err.Error(), `"b"`) {
		t.Fatalf("want an unknown-key error naming b, got %v", err)
	}
}

func TestValidateRefusesASignalWithoutThreadTruth(t *testing.T) {
	src := `{"t":"signal","at":"2026-12-01T09:00:00-05:00","signal":{"source":"gmail","externalId":"m-1","version":"1"},"triage":null,"label":{}}
`
	sc, err := ParseScenario(strings.NewReader(src), "bad")
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.Validate(); err == nil || !strings.Contains(err.Error(), "thread_truth") {
		t.Fatalf("want a missing thread_truth error, got %v", err)
	}
}

func TestDaysCountsSimulatedDaysNotTheGapBetweenScenes(t *testing.T) {
	sc, err := LoadScenario("testdata/scenarios/adversarial.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if got := sc.Days(); got != 9 { // Thu 24 Sep, then Wed 28 Oct to Wed 4 Nov
		t.Fatalf("days = %d", got)
	}
}

func TestValidateRefusesAnUnknownTimeZone(t *testing.T) {
	src := `{"t":"meta","at":"2026-12-01T09:00:00-05:00","name":"x","tz":"Mars/Olympus"}
`
	sc, _ := ParseScenario(strings.NewReader(src), "x")
	if err := sc.Validate(); err == nil || !strings.Contains(err.Error(), "Mars/Olympus") {
		t.Fatalf("want a tz error, got %v", err)
	}
}
