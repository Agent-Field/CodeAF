package config

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/crewroute"
)

// untouchedProfile is crewProfile before anyone chose Task models.
func untouchedProfile(t *testing.T) string {
	t.Helper()
	dir := crewProfile(t)
	if err := writeProfileValues(dir, map[string]any{KeyTaskModelsMode: removeProfileKey}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TASK MODELS DEFAULT TO THE WORKSPACE MODEL FOR EVERY ROLE (dogfood t-9iie).
// An untouched profile once routed Auto per role over every model a provider
// lists, up to the dearest, with nobody having asked for it. Now a profile
// that never set Task models up runs every role on the workspace default
// model (the one new chats start on), and Auto is the person's opt-in. A
// person who set Auto up before it was written down as a choice — a role pin,
// an allowed-models rule, a one model kept from switching back — stays on
// Auto, and an explicit Auto is written as `auto` and stays.
func TestTaskModelsDefaultToTheWorkspaceModelForEveryRole(t *testing.T) {
	dir := untouchedProfile(t)
	if err := WriteChatModel(dir, "deepseek/deepseek-v4-flash"); err != nil {
		t.Fatal(err)
	}
	d, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: openTask}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Mode != crewroute.ModeOne {
		t.Errorf("an untouched profile admits a task in %q, want one model (the workspace default)", d.Mode)
	}
	for _, seat := range crewroute.Seats {
		if pick := d.Seat(seat); pick.Model != "deepseek/deepseek-v4-flash" {
			t.Errorf("%s runs %s, want the workspace default", seat, pick.Model)
		}
	}
	state, _, err := TaskModelsAt(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != crewroute.ModeOne || state.One == nil || state.One.Model != "deepseek/deepseek-v4-flash" {
		t.Errorf("Task models read %q one=%+v, want one model, the workspace default", state.Mode, state.One)
	}
	// The default follows the workspace model while nobody chose Task models.
	if err := WriteChatModel(dir, "moonshotai/kimi-k3"); err != nil {
		t.Fatal(err)
	}
	if one, _ := TaskModelsDefaultAt(dir); one.Model != "moonshotai/kimi-k3" {
		t.Errorf("after the default changed the one model is %q, want the new default", one.Model)
	}

	// Auto is an explicit choice: written as `auto`, it stays.
	applyTaskModels(t, dir, TaskModelsChange{Mode: modePtr(crewroute.ModeAuto)})
	if raw, held := persistedString(dir, KeyTaskModelsMode); !held || raw != string(crewroute.ModeAuto) {
		t.Errorf("choosing Auto wrote %q (held %v), want the explicit row auto", raw, held)
	}
	if d, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: openTask}}); err != nil || d.Mode != crewroute.ModeAuto {
		t.Errorf("an explicit Auto admits in %q, %v", d.Mode, err)
	}

	// Set up for Auto before Auto was written down: not moved.
	pinned := untouchedProfile(t)
	if err := writeProfileValue(pinned, tierKeyFor(CrewSeatTier(crewroute.Checker)), "moonshotai/kimi-k3"); err != nil {
		t.Fatal(err)
	}
	if _, ok := TaskModelsDefaultAt(pinned); ok {
		t.Error("a profile with a role pin is on the default, want Auto kept")
	}
	back := untouchedProfile(t)
	if err := writeProfileValue(back, KeyTaskModelsOne, "z-ai/glm-5.3-flash@openrouter"); err != nil {
		t.Fatal(err)
	}
	if _, ok := TaskModelsDefaultAt(back); ok {
		t.Error("a profile that switched back from one model is on the default, want Auto kept")
	}

	// A rule changed on the default keeps the profile on one model, written
	// down: it never turns to Auto unasked.
	ruled := untouchedProfile(t)
	if err := WriteChatModel(ruled, "deepseek/deepseek-v4-flash"); err != nil {
		t.Fatal(err)
	}
	applyTaskModels(t, ruled, TaskModelsChange{Ticks: []TaskModelTick{{Model: "moonshotai/kimi-k3", Provider: "openrouter", Allowed: false}}})
	if TaskModelsModeAt(ruled) != crewroute.ModeOne {
		t.Errorf("a rule changed on the default turned the profile to %q", TaskModelsModeAt(ruled))
	}
	if one, ok := TaskOneModelAt(ruled); !ok || one.Model != "deepseek/deepseek-v4-flash" {
		t.Errorf("the default's model was not written down: %+v %v", one, ok)
	}
}

// USE DEFAULT CLEARS A CHOSEN ONE MODEL (t-4c4l). Once "One model for every
// task" was picked there was no way back to the workspace default: only Auto
// per role or another model. Use default drops the chosen one model and
// follows the workspace default again, and says so (FollowsDefault), even on
// a profile that set Auto up (a rule) before, and a later rule change does not
// freeze the default's model into a chosen one.
func TestUseDefaultClearsAChosenOneModelAndFollowsTheWorkspaceModel(t *testing.T) {
	dir := untouchedProfile(t)
	if err := WriteChatModel(dir, "deepseek/deepseek-v4-flash"); err != nil {
		t.Fatal(err)
	}
	applyTaskModels(t, dir, TaskModelsChange{Ticks: []TaskModelTick{{Model: "moonshotai/kimi-k3", Provider: "openrouter", Allowed: false}}})
	applyTaskModels(t, dir, TaskModelsChange{Mode: modePtr(crewroute.ModeOne), One: &CrewPin{Model: "z-ai/glm-5.3-flash"}})
	if state, _, err := TaskModelsAt(context.Background(), dir); err != nil || state.FollowsDefault {
		t.Fatalf("a chosen one model reads as the default: %+v %v", state, err)
	}

	applyTaskModels(t, dir, TaskModelsChange{UseDefault: true})
	if _, held := persistedValue(dir, KeyTaskModelsOne); held {
		t.Error("Use default kept the chosen one model")
	}
	state, _, err := TaskModelsAt(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !state.FollowsDefault || state.Mode != crewroute.ModeOne || state.One == nil || state.One.Model != "deepseek/deepseek-v4-flash" {
		t.Errorf("after Use default Task models read %q one=%+v follows=%v, want the workspace default", state.Mode, state.One, state.FollowsDefault)
	}
	if d, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: openTask}}); err != nil || d.Seat(crewroute.Worker).Model != "deepseek/deepseek-v4-flash" {
		t.Errorf("after Use default a task runs %+v, %v", d.Seat(crewroute.Worker), err)
	}
	// It follows the workspace model as it changes, through a later rule change.
	applyTaskModels(t, dir, TaskModelsChange{Ticks: []TaskModelTick{{Model: "moonshotai/kimi-k3", Provider: "openrouter", Allowed: true}}})
	if err := WriteChatModel(dir, "moonshotai/kimi-k3"); err != nil {
		t.Fatal(err)
	}
	if state, _, _ := TaskModelsAt(context.Background(), dir); !state.FollowsDefault || state.One == nil || state.One.Model != "moonshotai/kimi-k3" {
		t.Errorf("the default did not follow the workspace model: %+v", state)
	}
	// Use default goes with no other part of a change.
	if err := ApplyTaskModels(context.Background(), dir, TaskModelsChange{UseDefault: true, Mode: modePtr(crewroute.ModeAuto)}); err == nil {
		t.Error("Use default with a mode was accepted")
	}
}
