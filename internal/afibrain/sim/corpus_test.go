package sim_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

func TestCorpusFilesValidate(t *testing.T) {
	files := sim.Corpus()
	if len(files) < 35 {
		t.Fatalf("corpus has %d files, want about 40", len(files))
	}
	horizons := map[int]int{}
	total := 0
	for _, f := range files {
		total += len(f.Data)
		sc, err := f.Load()
		if err != nil {
			t.Fatal(err)
		}
		if err := sc.Validate(); err != nil {
			t.Fatal(err)
		}
		keys := sc.Keys()
		for _, o := range sc.Oracles {
			for k := range o.Threads {
				if !keys[k] {
					t.Errorf("%s: oracle %q names %q", f.Name, o.Name, k)
				}
			}
		}
		horizons[sc.Days()]++
	}
	if total > 3<<20 {
		t.Errorf("corpus is %d bytes, want under 3 MB", total)
	}
	t.Logf("%d files, %d bytes, days histogram %v", len(files), total, horizons)
}

// The committed corpus is exactly what CorpusSpecs generate today.
func TestCorpusIsRegeneratedFromItsSpecs(t *testing.T) {
	want := map[string][]byte{}
	for _, o := range sim.CorpusSpecs() {
		sc := gen(t, o)
		want[sc.Name()] = sc.JSONL()
	}
	got := sim.Corpus()
	if len(got) != len(want) {
		t.Fatalf("corpus has %d files, specs make %d: run go run ./cmd/afisim -corpus internal/afibrain/sim/testdata/corpus", len(got), len(want))
	}
	for _, f := range got {
		if !bytes.Equal(f.Data, want[f.Name]) {
			t.Errorf("%s is stale: run go run ./cmd/afisim -corpus internal/afibrain/sim/testdata/corpus", f.Name)
		}
	}
}

func TestNoBannedNameInTheCorpus(t *testing.T) {
	err := filepath.Walk(sim.CorpusDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if n, bad := sim.ContainsBanned(b); bad {
			t.Errorf("%s names %q", path, n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, bad := sim.ContainsBanned([]byte("Report for " + strings.ToUpper(sim.Banned()[0]))); !bad || n != sim.Banned()[0] {
		t.Fatal("the banned check itself must match case-insensitively")
	}
}

func TestBatchWritesTheGridAndAManifest(t *testing.T) {
	dir := t.TempDir()
	es, err := sim.Batch(24, 1, 0.2, dir)
	if err != nil {
		t.Fatal(err)
	}
	personas, policies, perturbs := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, e := range es {
		personas[e.Persona], policies[e.Policy] = true, true
		for _, p := range e.Perturb {
			perturbs[p] = true
		}
		b, err := os.ReadFile(filepath.Join(dir, e.File))
		if err != nil {
			t.Fatal(err)
		}
		if len(b) != e.Bytes {
			t.Fatalf("%s: manifest says %d bytes, file has %d", e.File, e.Bytes, len(b))
		}
	}
	if len(personas) != 10 || len(policies) < 5 || len(perturbs) < 8 {
		t.Fatalf("grid covers %d personas, %d policies, %d perturbations", len(personas), len(policies), len(perturbs))
	}
	for _, f := range []string{"manifest.json", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
}
