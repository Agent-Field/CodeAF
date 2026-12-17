package session

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/connect"
	"github.com/Agent-Field/codeaf/internal/googleroute"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const googleDataRecord = "google_data"

type googleRouteRefusal struct{}

func (googleRouteRefusal) Error() string { return googleroute.ChatRefusal }

func isGoogleRouteRefusal(err error) bool {
	return err != nil && errors.As(err, new(googleRouteRefusal))
}

type googleDataKey struct{}

func (a *Agent) hasGoogleData() bool {
	return a.config.googleData != nil && a.config.googleData.Load()
}

func (a *Agent) inheritGoogleData(child *Agent) {
	if !child.hasGoogleData() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.markGoogleDataLocked()
}

func (a *Agent) markGoogleDataLocked() {
	if a.setGoogleDataLocked() {
		a.journalGoogleDataLocked()
	}
}

func (a *Agent) setGoogleDataLocked() bool {
	return a.config.googleData != nil && a.config.googleData.CompareAndSwap(false, true)
}

func (a *Agent) journalGoogleDataLocked() {
	if a.file != nil {
		a.file.writeLine(sessionEntry{Type: googleDataRecord, Timestamp: stamp()})
	}
}

// withGoogleEvidence carries a look's Google evidence to the model calls made
// from it, so the provider gate sees the restriction on a shared client.
func withGoogleEvidence(ctx context.Context, held bool) context.Context {
	if held {
		return provider.WithGoogleData(context.WithValue(ctx, googleDataKey{}, true))
	}
	return ctx
}

// judgeAdmission is what a standing judgment must clear before each candidate
// model: evidence from Google stays on an eligible route, and the day's limit.
func judgeAdmission(cfg Config, sight automation.Sight, model string) error {
	if sight.GoogleData && !googleClientSafe(cfg.serviceAndModelFor(model)) {
		return googleRouteRefusal{}
	}
	return DailyLimitReached(cfg)
}

func googleDataOnRequest(ctx context.Context, own *atomic.Bool) bool {
	return own != nil && own.Load() || ctx.Value(googleDataKey{}) == true
}

func (a *Agent) googleRouteLocked(model string) (modelsource.Connected, string) {
	if a.managedClient && a.clientPool != nil {
		return a.clientPool.serviceAndModelNext(model)
	}
	return a.config.serviceAndModelFor(model)
}

func (a *Agent) googleModelSafe(model string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return googleClientSafe(a.googleRouteLocked(model))
}

func (a *Agent) googleCurrentSafe() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return googleClientSafe(a.googleRouteLocked(a.model))
}

func (a *Agent) filterGoogleSafeModels(models []string) []string {
	var safe []string
	for _, model := range models {
		if a.googleModelSafe(model) {
			safe = append(safe, model)
		}
	}
	return safe
}

// The provider gate sees the client identity. A plan overflow can change the
// address without changing that identity, so both destinations must qualify.
func googleClientSafe(route modelsource.Connected, model string) bool {
	if !googleroute.SafeModel(route, model) {
		return false
	}
	if route.Overflow == nil || route.PlanPaused != config.PlanPausedUseMeter {
		return true
	}
	return googleroute.SafeAddressModel(route.Source.ID, route.Overflow.Address, model)
}

func (a *Agent) googleToolRefusal(tool string) string {
	if connect.IsGoogleTool(tool) && !a.googleCurrentSafe() {
		return googleroute.ToolRefusal
	}
	return ""
}

func (result toolResult) successfulInvocation() bool {
	return result.invoked && !result.isError && !result.harness && !result.rejected && result.err == nil
}

func (a *Agent) googleMediaRefusal(model string) error {
	if !a.hasGoogleData() {
		return nil
	}
	if !a.config.MediaGoogleSafe {
		return googleRouteRefusal{}
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return nil
	}
	if a.config.MediaRoute.Source.ID != "" || a.config.MediaRoute.Address != "" {
		if !googleClientSafe(a.config.MediaRoute, model) {
			return googleRouteRefusal{}
		}
		return nil
	}
	if !a.googleModelSafe(model) {
		return googleRouteRefusal{}
	}
	return nil
}

// withoutGoogleTools preserves the armed belt and its order for the next safe request.
func withoutGoogleTools(request *ai.Request) error {
	var kept []ai.ToolDefinition
	for i, definition := range request.Tools {
		if connect.IsGoogleTool(definition.Function.Name) {
			if kept == nil {
				kept = make([]ai.ToolDefinition, 0, len(request.Tools)-1)
				kept = append(kept, request.Tools[:i]...)
			}
		} else if kept != nil {
			kept = append(kept, definition)
		}
	}
	if kept != nil {
		request.Tools = kept
		if len(kept) == 0 {
			request.ToolChoice = nil
			return nil
		}
		if choice, ok := request.ToolChoice.(map[string]any); ok {
			if function, ok := choice["function"].(map[string]any); ok {
				if name, ok := function["name"].(string); ok && connect.IsGoogleTool(name) {
					request.ToolChoice = "auto"
				}
			}
		}
	}
	return nil
}

// replayGoogleResult reads the result's persisted outcome. Old results without an
// outcome are treated as potentially successful unless they carry a known refusal.
func replayGoogleResult(entry sessionEntry, calls *map[string]bool) bool {
	switch entry.Role {
	case "assistant":
		clear(*calls)
		for _, call := range entry.ToolCalls {
			if connect.IsGoogleTool(call.Function.Name) {
				if *calls == nil {
					*calls = make(map[string]bool, len(entry.ToolCalls))
				}
				(*calls)[call.ID] = true
			}
		}
	case "tool":
		if !(*calls)[entry.ToolCallID] {
			return false
		}
		delete(*calls, entry.ToolCallID)
		if mark := entry.Presentation; mark != nil {
			return !mark.HarnessMade && !mark.RejectedBeforeRun && !mark.Refused &&
				mark.ToolOutcome != "failed" && mark.ToolOutcome != "refused"
		}
		return entry.Content != googleroute.ToolRefusal
	}
	return false
}
