package run

import (
	"context"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// proofStep is the stock proof step: a chat that runs until proven.
func proofStep(max int) factory.Stage {
	return factory.Stage{Name: "proof", Kind: factory.StageChat, Ask: "show each claim in its own medium", Until: factory.UntilProven, Max: max}
}

// sixOfSeven is the dogfood proof report: six claims shown, the visual one not.
func sixOfSeven() factory.StageResult {
	claims := []factory.Claim{}
	for _, text := range []string{"vite builds", "tests pass", "renderer falls back", "scene is set up", "readme says how", "no secrets"} {
		claims = append(claims, factory.Claim{Text: text, OK: true, Evidence: "npm test exit 0", Medium: "test"})
	}
	claims = append(claims, factory.Claim{Text: "renders a spinning lit scene", Medium: "screenshot"})
	return factory.StageResult{Done: true, Claims: claims, Output: "six of seven shown", Spent: 0.05}
}

// t-487o: the pause a proof step asks names the claims it did not show, in
// the question the desk reads as Auto's reason and as a list on needs_you.
func TestAProofPauseNamesTheClaimsItDidNotShow(t *testing.T) {
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(context.Context, Job) (factory.StageResult, error) { return sixOfSeven(), nil }),
	}, nil)
	id := g.add("M1 scaffold", proofStep(1))
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	it := g.waitState(id, factory.StateNeedsYou)
	if want := "proof is not proven: 6 of 7 claims shown. Not shown: “renders a spinning lit scene”"; !strings.HasPrefix(it.Question, want) {
		t.Fatalf("question %q\nwant it to start %q", it.Question, want)
	}
	ny := api.FromItem(it).NeedsYou
	if ny == nil || strings.Join(ny.UnshownClaims, "|") != "renders a spinning lit scene" {
		t.Fatalf("needs_you %+v: want unshown_claims [renders a spinning lit scene]", ny)
	}
}
