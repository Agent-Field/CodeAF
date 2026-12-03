// Command afisim writes simulated Afi scenarios in the eval format.
//
//	go run ./cmd/afisim -persona founder -days 30 -seed 7 -perturb dup,ooo -policy slow -out <dir>
//	go run ./cmd/afisim -batch 100 -seed 1 -out <dir>         # grid + manifest.json
//	go run ./cmd/afisim -corpus internal/afibrain/sim/testdata/corpus
//	go run ./cmd/afisim -list
//
// It makes no model calls: bodies are templates, triage is the recorded
// cassette a correct triage would give, labels and oracles come from the
// simulator's truth.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

func main() {
	persona := flag.String("persona", "founder", "persona id ("+strings.Join(sim.PersonaIDs(), ", ")+")")
	days := flag.Int("days", 7, "simulated days (7, 30, 90, …)")
	seed := flag.Int64("seed", 1, "seed")
	perturb := flag.String("perturb", "", "comma-separated perturbations")
	policy := flag.String("policy", sim.PolicyResponsive, "simulated person")
	noise := flag.Float64("triage-noise", 0, "share of thread signals with deliberately wrong recorded triage")
	scale := flag.Float64("scale", 1, "mail volume multiplier")
	out := flag.String("out", ".", "output directory")
	batch := flag.Int("batch", 0, "write N scenarios over the persona × horizon × perturbation × policy grid")
	corpus := flag.String("corpus", "", "regenerate the committed corpus into this directory")
	list := flag.Bool("list", false, "list personas, events, perturbations and policies")
	flag.Parse()

	if err := run(*persona, *days, *seed, *perturb, *policy, *noise, *scale, *out, *batch, *corpus, *list); err != nil {
		fmt.Fprintln(os.Stderr, "afisim:", err)
		os.Exit(1)
	}
}

func run(persona string, days int, seed int64, perturb, policy string, noise, scale float64, out string, batch int, corpus string, list bool) error {
	switch {
	case list:
		for _, p := range sim.Personas() {
			fmt.Printf("persona     %-10s %s, %s\n", p.ID, p.Role, p.TZ)
		}
		for _, e := range sim.Events() {
			fmt.Printf("event       %-10s kind %s, area %q\n", e.Name, e.Kind, e.Area)
		}
		for _, p := range sim.Perturbations() {
			fmt.Printf("perturb     %-10s %s\n", p.Name, p.Doc)
		}
		for _, p := range sim.Policies() {
			fmt.Printf("policy      %-10s %s\n", p.Name, p.Doc)
		}
		return nil
	case corpus != "":
		old, err := filepath.Glob(filepath.Join(corpus, "*.jsonl"))
		if err != nil {
			return err
		}
		for _, f := range old {
			if err := os.Remove(f); err != nil {
				return err
			}
		}
		total := 0
		for _, o := range sim.CorpusSpecs() {
			sc, err := sim.Generate(o)
			if err != nil {
				return err
			}
			e, err := sim.Write(sc, corpus)
			if err != nil {
				return err
			}
			total += e.Bytes
			fmt.Println(sim.ReadmeLine(e))
		}
		fmt.Printf("%d scenarios, %d bytes\n", len(sim.CorpusSpecs()), total)
		return nil
	case batch > 0:
		es, err := sim.Batch(batch, seed, scale, out)
		if err != nil {
			return err
		}
		fmt.Printf("%d scenarios in %s (manifest.json)\n", len(es), out)
		return nil
	}
	o := sim.Options{Persona: persona, Days: days, Seed: seed, Policy: policy, TriageNoise: noise, Scale: scale}
	if perturb != "" {
		o.Perturb = strings.Split(perturb, ",")
	}
	sc, err := sim.Generate(o)
	if err != nil {
		return err
	}
	e, err := sim.Write(sc, out)
	if err != nil {
		return err
	}
	line := sim.ReadmeLine(e)
	fmt.Println(line)
	readme := filepath.Join(out, "README.md")
	if b, err := os.ReadFile(readme); err == nil && strings.Contains(string(b), line) {
		return nil // a rerun writes the same file and line
	}
	f, err := os.OpenFile(readme, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, line); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
