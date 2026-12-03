package triage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCassetteRecordsThenReplays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "triage.jsonl")
	real := &scripted{answers: []string{`{"kind":"travel","confidence":0.9}`, `{"kind":"expense","confidence":0.7}`}}
	rec, err := RecordCassette(path, real)
	if err != nil {
		t.Fatal(err)
	}
	a := StructuredRequest{System: "s", User: "signal one", Key: "sig_a", MaxTokens: 10}
	b := StructuredRequest{System: "s", User: "signal two", MaxTokens: 10}
	rawA, ua, err := rec.Complete(context.Background(), a)
	if err != nil || string(rawA) != `{"kind":"travel","confidence":0.9}` || ua.CostUSD != 0.0001 {
		t.Fatalf("record a: %s %+v %v", rawA, ua, err)
	}
	if _, _, err := rec.Complete(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if lines := strings.Count(strings.TrimSpace(string(data)), "\n") + 1; lines != 2 {
		t.Fatalf("cassette has %d lines:\n%s", lines, data)
	}

	play, err := LoadCassette(path)
	if err != nil {
		t.Fatal(err)
	}
	got, u, err := play.Complete(context.Background(), a)
	if err != nil || string(got) != string(rawA) || u.Model != Model || u.OutTokens != 100 {
		t.Fatalf("replay a: %s %+v %v", got, u, err)
	}
	// By signal id when the user content moved (a prompt tweak).
	moved := a
	moved.User = "signal one, reworded prompt"
	if got, _, err := play.Complete(context.Background(), moved); err != nil || string(got) != string(rawA) {
		t.Fatalf("replay by signal id: %s %v", got, err)
	}
	if got, _, err := play.Complete(context.Background(), b); err != nil || !strings.Contains(string(got), "expense") {
		t.Fatalf("replay b: %s %v", got, err)
	}
	if _, _, err := play.Complete(context.Background(), StructuredRequest{User: "never recorded"}); !errors.Is(err, ErrCassetteMiss) {
		t.Fatalf("miss: %v", err)
	}
	if len(real.calls) != 2 {
		t.Fatalf("replay called the real model: %d calls", len(real.calls))
	}
}

func TestCassetteDrivesTriage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "day.jsonl")
	rec, err := RecordCassette(path, &scripted{answers: []string{`{"kind":"travel","topic":{"key":"booking:QX7Z","title":"Boston trip","match":"top_trip"},"facts":[{"slot":"return","value":"UA902 EWR→YYZ Tue 18:05","confidence":0.9}],"confidence":0.9}`}})
	if err != nil {
		t.Fatal(err)
	}
	first, _, err := Triage(context.Background(), rec, &ledger{capUSD: 1}, cancelMail(), []Candidate{trip()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = rec.Close()
	play, err := LoadCassette(path)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := Triage(context.Background(), play, &ledger{capUSD: 1}, cancelMail(), []Candidate{trip()}, nil)
	if err != nil || again.Topic.Match != first.Topic.Match || len(again.Facts) != 1 || again.Facts[0].Value != first.Facts[0].Value {
		t.Fatalf("replayed triage differs: %+v vs %+v (%v)", again, first, err)
	}
}
