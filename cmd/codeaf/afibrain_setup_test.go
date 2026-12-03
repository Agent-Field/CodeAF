package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
)

// THE SHADOW WEEK STARTS WITHOUT A HAND IN THE CONFIG FILE. While the brain
// runs in shadow mode, afi.brain.status names each setup step still missing
// (the afi role's own model pin, a Google connection), so the desk can ask
// for it in one press. UNIT DATA: taskModelsBackend's synthetic catalog and
// key; nothing reaches a network or a model.

// afiSetupHost hosts a stub brain on backend with env, its status read
// through the wire.
func afiSetupHost(t *testing.T, backend *appBackend, env map[string]string, google bool) {
	t.Helper()
	useAfiFactories(t, func(AfiDeps) (wire.Brain, wire.HomeWriter) { return afiStatusBrain{}, nil }, nil)
	o := afiTestOptions(t, env, afiNoGoogle)
	o.ModelNow = afiModelNow
	o.Setup = func(ctx context.Context) []wire.SetupStep { return afiSetupSteps(ctx, google) }
	h, err := startAfiHost(o)
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	t.Cleanup(h.Close)
	backend.afi.Store(h)
}

func afiWireStatus(t *testing.T, backend *appBackend) wire.Status {
	t.Helper()
	out, err := appwire.Call(backend, "afi.brain.status", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("afi.brain.status: %v", err)
	}
	raw, _ := json.Marshal(out)
	var status wire.Status
	if err := json.Unmarshal(raw, &status); err != nil {
		t.Fatal(err)
	}
	return status
}

func afiSetupKinds(s wire.Status) []string {
	var kinds []string
	for _, step := range s.Setup {
		kinds = append(kinds, step.Kind)
	}
	return kinds
}

// IN SHADOW MODE, WITH NO AFI PIN AND NO GOOGLE, BOTH STEPS ARE ASKED. The
// recommended model is the one the afi role resolves to unpinned (here the
// person's chosen model), named and priced from the catalog; answering yes
// is the Models board's own write, after which the step is gone and the
// brain's calls go there.
func TestAfiShadowStatusAsksForTheMissingSetup(t *testing.T) {
	backend, _ := taskModelsBackend(t)
	insightModelListed(t)
	chosen := "deepseek/deepseek-v4.1-flash"
	if err := config.WriteChatModel(config.ProfileDir(), chosen); err != nil {
		t.Fatal(err)
	}
	afiSetupHost(t, backend, map[string]string{afiShadowEnv: "1"}, false)

	status := afiWireStatus(t, backend)
	if kinds := afiSetupKinds(status); len(kinds) != 2 || kinds[0] != wire.SetupModelPin || kinds[1] != wire.SetupGoogle {
		t.Fatalf("setup %+v, want the model pin then Google", status.Setup)
	}
	rec := status.Setup[0].Recommended
	if rec == nil || rec.ID != chosen || rec.Provider != "openrouter" || rec.Name == "" || rec.InPerM != 0.1 || rec.OutPerM != 0.2 {
		t.Fatalf("recommended %+v, want the chosen model priced from the catalog", rec)
	}
	if len(status.Setup[0].Candidates) != 0 {
		t.Fatalf("a resolved recommendation also listed candidates: %+v", status.Setup[0].Candidates)
	}

	pin, _ := json.Marshal(map[string]any{"pins": map[string]any{"afi": map[string]string{"id": rec.ID, "provider": rec.Provider}}})
	if _, err := appwire.Call(backend, "settings.models.set", pin); err != nil {
		t.Fatalf("the afi pin: %v", err)
	}
	if kinds := afiSetupKinds(afiWireStatus(t, backend)); len(kinds) != 1 || kinds[0] != wire.SetupGoogle {
		t.Fatalf("after the pin the setup is %v, want Google alone", kinds)
	}
	if got := afiModelNow(); got != chosen {
		t.Fatalf("the brain resolves to %q, want its pin", got)
	}
	// Under Auto the pin moves the brain off the person's model. (The write
	// above set the default's one model down for tasks, and one model is one
	// model at every rung, so it is Auto that lets a pin differ.)
	other, _ := json.Marshal(map[string]any{"mode": "auto", "pins": map[string]any{"afi": map[string]string{"id": "z-ai/glm-5.3-flash", "provider": "openrouter"}}})
	if _, err := appwire.Call(backend, "settings.models.set", other); err != nil {
		t.Fatalf("a second afi pin: %v", err)
	}
	if got := afiModelNow(); got != "z-ai/glm-5.3-flash" {
		t.Fatalf("the brain resolves to %q, want its pin", got)
	}
	if s := afiWireStatus(t, backend); s.Model != "z-ai/glm-5.3-flash" || len(s.Setup) != 1 {
		t.Fatalf("status %+v, want the pin named and Google still asked", s)
	}
}

// A PIN NEVER BUYS A WAY PAST THE PRICE CHECK: the Models board's write
// refuses an afi pin to a model with no published price, and the row is
// left as it was.
func TestAfiPinWriteRefusesAnUnpricedModel(t *testing.T) {
	backend, _ := taskModelsBackend(t)
	before := config.ModelRolesAt(config.ProfileDir())
	pin := json.RawMessage(`{"pins":{"afi":{"id":"z-ai/glm-next","provider":"openrouter"}}}`)
	if _, err := appwire.Call(backend, "settings.models.set", pin); wireCode(err) != appwire.CodeBadParams || !strings.Contains(err.Error(), "no published price") {
		t.Fatalf("an unpriced afi pin answered %v, want bad_params for its price", err)
	}
	// The same model is still pinnable where no call is quoted first.
	insight := json.RawMessage(`{"mode":"auto","pins":{"insight":{"id":"z-ai/glm-next","provider":"openrouter"}}}`)
	if _, err := appwire.Call(backend, "settings.models.set", insight); err != nil {
		t.Fatalf("an unpriced insight pin: %v", err)
	}
	before = config.ModelRolesAt(config.ProfileDir())
	if _, err := appwire.Call(backend, "settings.models.set", pin); err == nil {
		t.Fatal("an unpriced afi pin was written beside another pin")
	}
	if after := config.ModelRolesAt(config.ProfileDir()); after != before {
		t.Fatalf("the pins row moved from %q to %q", before, after)
	}
}

// WHEN THE UNPINNED AFI ROLE RESOLVES TO NO PRICED MODEL, THE STEP LISTS THE
// PRICED, AVAILABLE ONES instead, cheapest first, and recommends none.
func TestAfiShadowSetupListsPricedCandidatesWhenNothingResolves(t *testing.T) {
	backend, _ := taskModelsBackend(t)
	if err := config.WriteChatModel(config.ProfileDir(), "z-ai/glm-next"); err != nil {
		t.Fatal(err)
	}
	if _, err := appwire.Call(backend, "settings.models.set", json.RawMessage(`{"mode":"auto"}`)); err != nil {
		t.Fatal(err)
	}
	afiSetupHost(t, backend, map[string]string{afiShadowEnv: "1"}, true)
	status := afiWireStatus(t, backend)
	if len(status.Setup) != 1 || status.Setup[0].Kind != wire.SetupModelPin {
		t.Fatalf("setup %+v, want the model pin alone (Google is connected)", status.Setup)
	}
	step := status.Setup[0]
	if step.Recommended != nil || len(step.Candidates) == 0 {
		t.Fatalf("step %+v, want candidates and no recommendation", step)
	}
	if step.Candidates[0].ID != "deepseek/deepseek-v4-flash" {
		t.Fatalf("first candidate %+v, want the cheapest priced model", step.Candidates[0])
	}
	for i, c := range step.Candidates {
		if c.ID == "z-ai/glm-next" || c.OutPerM <= 0 || c.Provider == "" {
			t.Fatalf("candidate %+v is not a priced, routable model", c)
		}
		if i > 0 && c.InPerM+c.OutPerM < step.Candidates[i-1].InPerM+step.Candidates[i-1].OutPerM {
			t.Fatalf("candidates out of price order: %+v", step.Candidates)
		}
	}
	// Picking one is the same write, and the brain then runs there.
	pick := step.Candidates[0]
	pin, _ := json.Marshal(map[string]any{"pins": map[string]any{"afi": map[string]string{"id": pick.ID, "provider": pick.Provider}}})
	if _, err := appwire.Call(backend, "settings.models.set", pin); err != nil {
		t.Fatalf("the candidate's pin: %v", err)
	}
	if got := afiModelNow(); got != pick.ID {
		t.Fatalf("the brain resolves to %q, want the candidate pinned", got)
	}
}

// ONE MODEL IS ONE MODEL AT EVERY RUNG, the brain included, so where it
// governs (chosen, or the default's one model a pin write sets down) a pin
// would not move the brain: an unpriced one model lists no candidates, and
// the step only says a priced model is needed.
func TestAfiShadowSetupListsNoCandidatesAOneModelWouldOverrule(t *testing.T) {
	backend, _ := taskModelsBackend(t)
	if err := config.WriteChatModel(config.ProfileDir(), "z-ai/glm-next"); err != nil {
		t.Fatal(err)
	}
	afiSetupHost(t, backend, map[string]string{afiShadowEnv: "1"}, true)
	status := afiWireStatus(t, backend)
	if len(status.Setup) != 1 || status.Setup[0].Kind != wire.SetupModelPin {
		t.Fatalf("setup %+v, want the model pin step", status.Setup)
	}
	if step := status.Setup[0]; step.Recommended != nil || len(step.Candidates) != 0 {
		t.Fatalf("step %+v, want neither a recommendation nor candidates under one model", step)
	}
}

// OUTSIDE SHADOW MODE THE STATUS ASKS NOTHING: the setup belongs to the
// shadow week the owner opted into.
func TestAfiStatusAsksNoSetupOutsideShadowMode(t *testing.T) {
	backend, _ := taskModelsBackend(t)
	afiSetupHost(t, backend, nil, false)
	if s := afiWireStatus(t, backend); len(s.Setup) != 0 {
		t.Fatalf("setup %+v outside shadow mode", s.Setup)
	}
}
