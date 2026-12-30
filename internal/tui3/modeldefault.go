package tui3

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/roles"
)

const noAvailableModelWord = "no available model · connect a provider or refresh /model"

// availableConversationModel keeps a preferred model only when it is listed.
// Otherwise the first available chat row in provider order supplies the default.
// Notice and connection rows never qualify, and a thinking level is kept only
// when the model it belongs to is still available.
func availableConversationModel(preferred string, rows []Model) (Model, bool) {
	if row, ok := listedModel(preferred, rows); ok {
		return row, true
	}
	for _, row := range rows {
		if availableChatRow(row) {
			return row, true
		}
	}
	return Model{}, false
}

func (a *app) isAvailableModel(id string) bool {
	_, ok := listedModel(id, a.modelList())
	return ok
}

func availableChatRow(row Model) bool {
	return !row.Unavailable && !row.AddProvider && strings.TrimSpace(row.ID) != "" && chatModel(row)
}

// listedModel returns the catalog's matched row, even if a saved Ollama id
// still names the default tag that the listing leaves implicit.
func listedModel(id string, rows []Model) (Model, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Model{}, false
	}
	bare, effort := roles.SplitEffort(id)
	var legacy Model
	for _, row := range rows {
		if !availableChatRow(row) {
			continue
		}
		if strings.EqualFold(row.ID, bare) {
			row.ID = id
			return row, true
		}
		if legacy.ID == "" && modelsource.MatchesLegacyLatest(row.sourceID, bare, row.ID) {
			legacy = row
		}
	}
	if legacy.ID != "" && effort != "" {
		legacy.ID += ":" + effort
	}
	return legacy, legacy.ID != ""
}

// runOnlyModel is the model a conversation should run on. The saved choice
// wins whenever it is listed. While it is not, the replacement already running
// stays as long as it is listed: a disconnect's receipt names that replacement,
// and a refreshed catalog that lists another row first must not move the
// conversation between turns. Only then does the first listed row take over.
func runOnlyModel(configured, running string, rows []Model) (Model, bool) {
	if model, ok := listedModel(configured, rows); ok {
		return model, true
	}
	if model, ok := listedModel(running, rows); ok {
		return model, true
	}
	return availableConversationModel("", rows)
}

// runningModel is the model an agent's next request uses, counting a selection
// still on its way to the engine.
func runningModel(agent Agent) string {
	if pending := pendingModelSelection(agent); pending != nil {
		return pending.model
	}
	return agent.Model()
}

// ensureAvailableModel reconciles a local conversation with its picker catalog.
// A launch preference is not evidence of availability. An automatic choice uses
// the off-loop run-only door without saving a preference the person did not
// choose. With no rows, only the display is cleared: the engine has no unset-model
// door, and the empty-catalog checks keep that old preference from being used.
func (a *app) ensureAvailableModel() bool {
	if rename := a.deferredModelRename; rename != nil {
		// Relabel only at the owning conversation's turn/replay boundary.
		if a.state != stateWorking && !a.hostReplayLoading {
			a.deferredModelRename = nil
			a.applyModelRename(rename)
		}
	}
	if a.agent == nil {
		return true
	}
	pending := pendingModelSelection(a.agent)
	if pending != nil {
		// Returning before the ask completes still shows the chosen model.
		a.model = pending.model
		if pending.window > 0 {
			a.ctxWindow = pending.window
		}
	}
	if !a.requireListedModel {
		return true
	}
	// An answering request keeps its model until it settles. The turn-end path
	// reconciles the next request after the catalog notification has landed.
	if a.state == stateWorking {
		return a.model != ""
	}
	// A later explicit pick or relabel owns its place on the line. Automatic
	// selections may follow a newer catalog while an earlier ask is unfinished.
	if pending != nil && !pending.temporary {
		return a.model != ""
	}
	// a.model already shows a pending selection; an empty display asks the engine.
	running := a.model
	if running == "" {
		running = a.agent.Model()
	}
	model, ok := runOnlyModel(a.configuredModel(), running, a.modelList())
	if !ok {
		a.model, a.ctxWindow = "", 0
		a.hudStale = true
		return false
	}
	if model.ID != a.model || (pending == nil && model.ID != a.agent.Model()) {
		a.useModelForNow(model.ID, model.ContextLength)
		a.hudStale = true
	}
	return a.model == model.ID
}
