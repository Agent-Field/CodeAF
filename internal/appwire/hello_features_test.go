package appwire

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// legacyWithFeature is the previous append rule. It preserves the caller's
// list and copies it only when appending a word absent from the list.
func legacyWithFeature(hello Hello, feature string) Hello {
	for _, f := range hello.Features {
		if f == feature {
			return hello
		}
	}
	hello.Features = append(append([]string(nil), hello.Features...), feature)
	return hello
}

func legacyConnectionHello(hello Hello, engine Engine) Hello {
	hello.Contract = Contract
	hello.Methods = slices.Sorted(maps.Keys(methods))
	hello = legacyWithFeature(hello, FeatureHelloMethods)
	// Standalone helpers still use the prior clone-on-append rule. The shared
	// capability checks keep the oracle focused on how their words are added.
	return withEngineFeatures(hello, engine)
}

func assertLegacyHelloLine(t *testing.T, line []byte, seed Hello, engine Engine) {
	t.Helper()
	want, err := (frame{event: EventHello, data: legacyConnectionHello(seed, engine)}).encode(1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(line, want) {
		i := 0
		for i < min(len(line), len(want)) && line[i] == want[i] {
			i++
		}
		t.Fatalf("%T hello differs at byte %d: got %q, want %q", engine, i,
			line[max(0, i-20):min(len(line), i+90)], want[max(0, i-20):min(len(want), i+90)])
	}
}

type manyHelloCapabilities struct {
	orgTaskActionEngine
	Errander
	Collector
	ChatEntryPageReader
	PairedClientManager
	KnowledgeExcluder
	KnowledgeHolder
	LocalLinkUnfurler
	PersonalSkillCatalog
	SkillDrafter
	SpendReporter
}

type fewHelloCapabilities struct {
	fakeEngine
	ChatEntryPageReader
	KnowledgeHolder
}

func TestServeHelloMatchesThePreviousWireBytes(t *testing.T) {
	for _, engine := range []Engine{
		&fakeEngine{}, &factoryEngine{}, &orgTaskActionEngine{}, &afiWireEngine{},
		&peopleSearchEngine{}, &askSummaryEngine{}, &suggestTeamEngine{}, &collaborationTeamEngine{},
		&referenceFixture{viewer: "priya"}, &captureLibrary{fakeEngine: &fakeEngine{}},
		&fileSearchLibrary{fakeEngine: &fakeEngine{}}, &errandEngine{}, &clientToolsEngine{},
		&fakeCollector{fakeEngine: &fakeEngine{}}, &fakePictureKeeper{fakeEngine: &fakeEngine{}},
		&connectorEngine{fakeEngine: &fakeEngine{}}, &graphEngine{fakeEngine: &fakeEngine{}},
		&slashEngine{fakeEngine: &fakeEngine{}}, &ledgerEngine{},
		&sendingEngine{fakeEngine: &fakeEngine{}, offered: true}, &sendingEngine{fakeEngine: &fakeEngine{}},
		plainSendingEngine{&fakeEngine{}}, &manyHelloCapabilities{}, &fewHelloCapabilities{},
	} {
		t.Run(fmt.Sprintf("%T", engine), func(t *testing.T) {
			for _, features := range [][]string{nil, {}, {"custom", FeatureHelloMethods, "custom", FeatureHelloMethods, FeatureAgentEffortRungs}} {
				// Extra caller capacity makes an accidental append into the caller's
				// slice observable even when its length stays the same.
				backing := make([]string, len(features)+8)
				copy(backing, features)
				seed := Hello{Version: "test", PID: 42, Home: "/fixture", Methods: []string{"ignored"}}
				if features != nil {
					seed.Features = backing[:len(features)]
				}
				var out bytes.Buffer
				if err := NewServer(&out).Serve(context.Background(), strings.NewReader(""), seed, engine); err != nil {
					t.Fatal(err)
				}
				assertLegacyHelloLine(t, bytes.TrimSuffix(out.Bytes(), []byte("\n")), seed, engine)
				if !slices.Equal(backing[:len(features)], features) || !slices.Equal(backing[len(features):], make([]string, 8)) {
					t.Fatalf("caller slice was written: %q", backing)
				}
			}
		})
	}
}

func TestHelloFeatureAssemblyUsesAtMostHalfTheAllocations(t *testing.T) {
	seed := Hello{Features: []string{"custom", FeatureHelloMethods, "custom"}}
	for _, engine := range []Engine{&fewHelloCapabilities{}, &manyHelloCapabilities{}} {
		t.Run(fmt.Sprintf("%T", engine), func(t *testing.T) {
			// Retain the hello as a caller would so the measurement covers
			// construction without writer or JSON allocations.
			var sink Hello
			before := testing.AllocsPerRun(50, func() { sink = legacyConnectionHello(seed, engine) })
			after := testing.AllocsPerRun(50, func() { sink = connectionHello(seed, engine) })
			if after > before/2 {
				t.Fatalf("hello with %d features allocates %.0f times, want at most half of %.0f", len(sink.Features), after, before)
			}
			t.Logf("%d features, %.0f to %.0f allocations", len(sink.Features), before, after)
		})
	}
}
