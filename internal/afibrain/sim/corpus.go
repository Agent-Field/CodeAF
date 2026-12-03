package sim

import (
	"bytes"
	"embed"
	"io/fs"
	"path"
	"sort"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
)

//go:embed testdata/corpus
var corpusFS embed.FS

// CorpusDir is the corpus's path inside this package.
const CorpusDir = "testdata/corpus"

// CorpusSpecs are the fixed options the committed corpus is generated from
// (go run ./cmd/afisim -corpus internal/afibrain/sim/testdata/corpus): mostly
// weeks, a few 30-day runs and two 90-day runs, covering every persona,
// perturbation and policy.
func CorpusSpecs() []Options {
	const wk, mo, qt = 0.25, 0.1, 0.04
	var out []Options
	// One baseline week per persona.
	for i, p := range PersonaIDs() {
		out = append(out, Options{Persona: p, Days: HorizonWeek, Seed: int64(101 + i), Scale: wk})
	}
	// One week per perturbation, on a persona whose zone can take it.
	ptPersona := map[string]string{"dup": "founder", "ooo": "sales", "dst": "parent", "tzmove": "traveler", "noise3": "freelancer",
		"quiet": "student", "revive": "founder", "phish": "ea", "spoof": "landlord", "inject": "freelancer", "contra": "parent", "outage": "oncall"}
	for i, p := range perturbations {
		days := HorizonWeek
		if p.Name == "dst" {
			days = 10
		}
		out = append(out, Options{Persona: ptPersona[p.Name], Days: days, Seed: int64(201 + i), Perturb: []string{p.Name}, Scale: wk})
	}
	// One week per non-default policy.
	polPersona := map[string]string{PolicySlow: "parent", PolicyIgnore: "sales", PolicyDismiss: "student", PolicyRename: "ea",
		PolicyMove: "founder", PolicyDecline: "traveler"}
	for i, p := range policies[1:] {
		out = append(out, Options{Persona: polPersona[p.Name], Days: HorizonWeek, Seed: int64(301 + i), Policy: p.Name, Scale: wk})
	}
	// Wrong recorded triage, and stacked perturbations.
	out = append(out,
		Options{Persona: "founder", Days: HorizonWeek, Seed: 401, TriageNoise: 0.15, Scale: wk},
		Options{Persona: "sales", Days: HorizonWeek, Seed: 402, TriageNoise: 0.15, Scale: wk},
		Options{Persona: "oncall", Days: HorizonWeek, Seed: 403, Perturb: []string{"dup", "ooo"}, Policy: PolicySlow, Scale: wk},
		Options{Persona: "ea", Days: HorizonWeek, Seed: 404, Perturb: []string{"phish", "spoof", "inject"}, Scale: wk},
	)
	// Months: channel earning, quiet folding, archive, recall across weeks.
	out = append(out,
		Options{Persona: "founder", Days: HorizonMonth, EventScale: 0.6, Seed: 501, Scale: mo},
		Options{Persona: "parent", Days: HorizonMonth, EventScale: 0.6, Seed: 502, Policy: PolicyDismiss, Scale: mo},
		Options{Persona: "sales", Days: HorizonMonth, EventScale: 0.6, Seed: 503, Policy: PolicyRename, Scale: mo},
		Options{Persona: "traveler", Days: HorizonMonth, EventScale: 0.6, Seed: 504, Policy: PolicyMove, Scale: mo},
		Options{Persona: "freelancer", Days: HorizonMonth, EventScale: 0.6, Seed: 505, Policy: PolicyDecline, Scale: mo},
		Options{Persona: "ea", Days: HorizonMonth, EventScale: 0.6, Seed: 506, Policy: PolicyIgnore, Perturb: []string{"quiet"}, Scale: mo},
	)
	// Quarters: memory and forgetting over weeks.
	out = append(out,
		Options{Persona: "founder", Days: HorizonQuarter, EventScale: 0.4, Seed: 601, Perturb: []string{"revive"}, Scale: qt},
		Options{Persona: "landlord", Days: HorizonQuarter, EventScale: 0.4, Seed: 602, Policy: PolicySlow, Scale: qt},
	)
	return out
}

// CorpusFile is one committed corpus scenario.
type CorpusFile struct {
	Name string
	Data []byte
}

// Load parses the file as the eval package reads it.
func (c CorpusFile) Load() (*eval.Scenario, error) {
	return eval.ParseScenario(bytes.NewReader(c.Data), c.Name)
}

// Corpus lists the committed corpus, sorted by name, for the integrator to
// loop: for _, f := range sim.Corpus() { sc, _ := f.Load(); ... }.
func Corpus() []CorpusFile {
	names, _ := fs.Glob(corpusFS, CorpusDir+"/*.jsonl")
	sort.Strings(names)
	out := make([]CorpusFile, 0, len(names))
	for _, n := range names {
		b, err := corpusFS.ReadFile(n)
		if err != nil {
			continue
		}
		base := path.Base(n)
		out = append(out, CorpusFile{Name: base[:len(base)-len(".jsonl")], Data: b})
	}
	return out
}
