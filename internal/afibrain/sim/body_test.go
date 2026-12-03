package sim_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

func TestABodyWriterChangesProseButNeverLabelsOrOracles(t *testing.T) {
	o := sim.Options{Persona: "parent", Days: 7, Seed: 41, Scale: 0.3}
	plain := gen(t, o)
	fake := &sim.FakeWriter{}
	o.Bodies = fake
	prose := gen(t, o)
	if fake.Calls == 0 {
		t.Fatal("the writer was never called")
	}
	changed := 0
	for i, l := range prose.Signals {
		p := plain.Signals[i]
		if l.Signal.Body != p.Signal.Body {
			changed++
		}
		a, _ := json.Marshal(l.Label)
		b, _ := json.Marshal(p.Label)
		if string(a) != string(b) {
			t.Fatalf("%s: label changed with the body", l.ID())
		}
	}
	if changed == 0 {
		t.Fatal("no body changed")
	}
	a, _ := json.Marshal(plain.Oracles)
	b, _ := json.Marshal(prose.Oracles)
	if string(a) != string(b) {
		t.Fatal("the oracles changed with the bodies")
	}
}

type leaky struct{}

func (leaky) Write(_ context.Context, r sim.BodyRequest) (sim.Body, error) {
	return sim.Body{Subject: r.Subject, Body: r.Body + " (needs_you: true)", FromName: r.FromName}, nil
}

type lossy struct{}

func (lossy) Write(_ context.Context, r sim.BodyRequest) (sim.Body, error) {
	return sim.Body{Subject: "Hello", Body: "Something happened.", FromName: r.FromName}, nil
}

func TestALeakyOrLossyBodyKeepsItsTemplate(t *testing.T) {
	o := sim.Options{Persona: "parent", Days: 7, Seed: 41, Scale: 0.3}
	plain := gen(t, o)
	for _, w := range []sim.BodyWriter{leaky{}, lossy{}} {
		o.Bodies = w
		got := gen(t, o)
		if string(got.JSONL()) != string(plain.JSONL()) {
			t.Fatalf("%T: a body that fails the lint was kept", w)
		}
	}
	if err := sim.LintBody(sim.Body{Body: "Your thread_truth is"}, nil); err == nil {
		t.Fatal("a label word must fail the lint")
	}
	if err := sim.LintBody(sim.Body{Body: "Flight AC612 moved to 9:40 AM"}, []string{"9:40 AM"}); err != nil {
		t.Fatal(err)
	}
}

func TestBodiesAreCachedByEventHash(t *testing.T) {
	dir := t.TempDir()
	fake := &sim.FakeWriter{}
	o := sim.Options{Persona: "sales", Days: 7, Seed: 43, Scale: 0.3, Bodies: sim.CachedWriter{Dir: dir, Inner: fake}}
	first := gen(t, o)
	calls := fake.Calls
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if calls == 0 || len(files) == 0 {
		t.Fatalf("calls %d, cached files %d", calls, len(files))
	}
	again := gen(t, o)
	if fake.Calls != calls {
		t.Fatalf("a rerun called the writer %d more times", fake.Calls-calls)
	}
	if string(first.JSONL()) != string(again.JSONL()) {
		t.Fatal("a cached rerun is not identical")
	}
	b, _ := os.ReadFile(files[0])
	if !strings.Contains(string(b), "Hi,") {
		t.Fatalf("cache holds %s", b)
	}
}
