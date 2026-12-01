package session

import (
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const (
	modelObservationLife = 30 * time.Second
	ModelUnknown         = "unknown"
	ModelAvailable       = "available"
	ModelUnavailable     = "unavailable"
)

type ModelRoute struct {
	Model    string `json:"model"`
	Provider string `json:"provider"`
}

type ModelAvailability struct {
	Model       string      `json:"model"`
	Provider    string      `json:"provider"`
	State       string      `json:"state"`
	CheckedAt   time.Time   `json:"checked_at"`
	RetryAfterS int         `json:"retry_after_s,omitempty"`
	Fallback    *ModelRoute `json:"fallback,omitempty"`
}

type modelObservation struct {
	ModelAvailability
	route [sha256.Size]byte
}

func modelRoutePrint(service modelsource.Connected) [sha256.Size]byte {
	return sha256.Sum256([]byte(strings.Join([]string{
		service.Source.ID, service.Address, service.Door.ID, service.Key,
	}, "\x00")))
}

func (a *Agent) ModelAvailability(model string) ModelAvailability {
	a.mu.Lock()
	defer a.mu.Unlock()
	if model == "" {
		model = a.model
		if a.conversationModels != nil && a.modelForNowConfigured == "" {
			model = a.conversationModels.Main
		}
	}
	now := time.Now().UTC()
	out := a.modelAvailabilityLocked(model, now)
	if out.State == ModelUnavailable && a.conversationModels != nil && a.conversationModels.Fallback != "" && a.conversationModels.Fallback != model {
		fallback := a.modelAvailabilityLocked(a.conversationModels.Fallback, now)
		if fallback.State == ModelAvailable {
			out.Fallback = &ModelRoute{Model: fallback.Model, Provider: fallback.Provider}
		}
	}
	return out
}

func (a *Agent) modelAvailabilityLocked(model string, now time.Time) ModelAvailability {
	service := a.config.serviceFor(model)
	out := ModelAvailability{Model: model, Provider: service.Source.ID, State: ModelUnknown, CheckedAt: now}
	row, ok := a.modelObservations[model]
	if !ok || row.Model != model || row.route != modelRoutePrint(service) {
		return out
	}
	left := modelObservationLife - now.Sub(row.CheckedAt)
	if left <= 0 {
		return out
	}
	out = row.ModelAvailability
	if row.State == ModelUnavailable {
		out.RetryAfterS = int((left + time.Second - 1) / time.Second)
	}
	return out
}

// observeModelAvailability records only exact route evidence from the
// foreground request. A general network, quota, or provider failure cannot
// establish that the selected model itself is unavailable.
func (a *Agent) observeModelAvailability(model string, service modelsource.Connected, err error) {
	if model == "" || service.Source.ID == "" {
		return
	}
	state := ModelAvailable
	if err != nil {
		kind, _ := provider.RouteFailureOf(err)
		var refusal *provider.APIError
		if kind != provider.RouteUnavailable || !errors.As(err, &refusal) {
			return
		}
		words := strings.ToLower(refusal.Message)
		if !refusal.Withdrawn && !strings.EqualFold(refusal.Code, "model_not_found") &&
			!strings.Contains(words, "model not found") && !strings.Contains(words, "is not a valid model id") {
			return
		}
		state = ModelUnavailable
	}
	out := ModelAvailability{Model: model, Provider: service.Source.ID, State: state, CheckedAt: time.Now().UTC()}
	route := modelRoutePrint(service)
	a.mu.Lock()
	if a.modelObservations == nil {
		a.modelObservations = map[string]modelObservation{}
	}
	for key, old := range a.modelObservations {
		if out.CheckedAt.Sub(old.CheckedAt) >= modelObservationLife {
			delete(a.modelObservations, key)
		}
	}
	previous := a.modelObservations[model]
	a.modelObservations[model] = modelObservation{ModelAvailability: out, route: route}
	hub := a.hub
	a.mu.Unlock()
	if previous.State == state && previous.route == route {
		return
	}
	observed := a.ModelAvailability(model)
	if observed.State == state && observed.CheckedAt == out.CheckedAt && observed.Provider == out.Provider {
		hub.send(Event{Kind: EventModelAvailability, Availability: &observed})
	}
}
