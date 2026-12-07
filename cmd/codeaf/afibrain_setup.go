package main

import (
	"context"
	"math"
	"sort"
	"strings"

	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/roles"
)

// THE SHADOW WEEK'S SETUP (wire.Status.Setup; internal/afibrain/wire's
// setup.go). In shadow mode afi.brain.status names each step still missing,
// so the person starts the week from the desk with one press each and never
// edits a file:
//
//   - the afi role's own pin. The model recommended is the one the role
//     resolves to unpinned, through the same ladder its calls follow (the one
//     model, a small-work row the person wrote, then their model; roles.Resolve),
//     when the task models list it priced, reachable and allowed. Its name and
//     price are that row's, which is the catalog's. Otherwise the step lists the
//     priced, reachable, allowed models, cheapest first, unless one model
//     governs every rung (then a pin would not move the brain, and the step
//     lists none: the person changes the one model in Models). No model is
//     named here: every id comes from the person's settings or the catalog.
//   - a Google connection, when none is connected.
//
// The answers are the app's own writes: settings.models.set pins.afi (which
// refuses an unpriced model) and the Google connect flow.

// afiSetupCandidates bounds the models a step lists when none is recommended.
const afiSetupCandidates = 5

// afiSetupSteps is what is missing, in the order to ask it.
func afiSetupSteps(ctx context.Context, googleConnected bool) []wire.SetupStep {
	var steps []wire.SetupStep
	if step, missing := afiModelPinStep(ctx); missing {
		steps = append(steps, step)
	}
	if !googleConnected {
		steps = append(steps, wire.SetupStep{Kind: wire.SetupGoogle})
	}
	return steps
}

// afiModelPinStep is the model pin step, or false when the afi role is pinned
// or the settings cannot be read.
func afiModelPinStep(ctx context.Context) (wire.SetupStep, bool) {
	settings, err := config.LoadKeyless()
	if err != nil || afiPinned(settings.ProfileDir) {
		return wire.SetupStep{}, false
	}
	step := wire.SetupStep{Kind: wire.SetupModelPin}
	rows, err := config.TaskModelRowsAt(ctx, settings.ProfileDir)
	if err != nil {
		return step, true
	}
	settings.Model = v3TalkModel("", settings)
	if model, err := factoryRoleModel(settings, roles.RoleAfi); err == nil {
		if choice, ok := afiChoiceFor(rows, model); ok {
			step.Recommended = &choice
			return step, true
		}
	}
	if !afiOneModelGoverns(settings.ProfileDir) {
		step.Candidates = afiCandidates(rows)
	}
	return step, true
}

// afiOneModelGoverns says one model answers every rung, the brain's too
// (v3SettleOneModel): the person chose one model, or nobody chose how tasks
// get models and a pin write would set the default's one model down. A pin to
// another model would not move the brain then, so none is offered.
func afiOneModelGoverns(profileDir string) bool {
	if config.TaskModelsModeAt(profileDir) == crewroute.ModeOne {
		return true
	}
	_, onDefault := config.TaskModelsDefaultAt(profileDir)
	return onDefault
}

// afiPinnable is a row the afi role may be pinned to: reachable, allowed,
// and priced (every brain call is quoted before it is sent).
func afiPinnable(row config.TaskModelRow) bool {
	return row.Available && row.Allowed && row.Price != nil && row.Price.OutPerM > 0
}

// afiChoiceFor is model's pinnable row. A floating alias is read through the
// catalog to the model it points at, since the rows list no alias.
func afiChoiceFor(rows []config.TaskModelRow, model string) (wire.ModelChoice, bool) {
	id, _ := roles.SplitEffort(strings.TrimSpace(model))
	if strings.HasPrefix(id, "~") {
		for _, m := range config.CrewCatalog() {
			if m.ID == id && m.AliasTarget != "" {
				id = m.AliasTarget
				break
			}
		}
	}
	for _, row := range rows {
		if afiPinnable(row) && (strings.EqualFold(row.Model.ID, id) || row.Send == id) {
			return afiChoice(row), true
		}
	}
	return wire.ModelChoice{}, false
}

// afiCandidates are the pinnable rows, once per model, cheapest first.
func afiCandidates(rows []config.TaskModelRow) []wire.ModelChoice {
	seen := map[string]bool{}
	var out []wire.ModelChoice
	for _, row := range rows {
		if !afiPinnable(row) || seen[row.Model.ID] {
			continue
		}
		seen[row.Model.ID] = true
		out = append(out, afiChoice(row))
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].InPerM+out[i].OutPerM, out[j].InPerM+out[j].OutPerM
		if a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > afiSetupCandidates {
		out = out[:afiSetupCandidates]
	}
	return out
}

func afiChoice(row config.TaskModelRow) wire.ModelChoice {
	name := strings.TrimSpace(row.Name)
	if name == "" {
		name = row.Model.ID
	}
	return wire.ModelChoice{ID: row.Model.ID, Provider: row.Provider, Name: name,
		InPerM: afiPerM(row.Price.InPerM), OutPerM: afiPerM(row.Price.OutPerM)}
}

// afiPerM drops the float noise a per-token price picks up on its way to a
// per-million one.
func afiPerM(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// afiGoogleConnected says a Google account is connected, read from the
// connections store alone (no network).
func (b *appBackend) afiGoogleConnected() bool {
	m, err := b.pluginManager()
	if err != nil {
		return false
	}
	for _, s := range m.Services() {
		if s.ID == "google" {
			return s.Connected
		}
	}
	return false
}
