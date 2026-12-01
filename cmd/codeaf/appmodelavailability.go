package main

import (
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

type appModelAvailabilityReader interface {
	ModelAvailability(string) session.ModelAvailability
}

func (b *appBackend) ModelAvailability(p appwire.ModelAvailabilityParams) (session.ModelAvailability, error) {
	out := session.ModelAvailability{Model: p.Model, State: session.ModelUnknown, CheckedAt: b.now().UTC()}
	if p.Agent == "" {
		return out, nil
	}
	a, endRead, err := b.findCrewReader(p.Agent)
	if err != nil {
		return out, err
	}
	defer endRead()
	live := b.liveOf(a)
	if live != nil && live.conn.modelAvailability != nil {
		return live.conn.modelAvailability.ModelAvailability(p.Model), nil
	}
	return out, nil
}

func appModelRefusal(live *appLive) error {
	if live.conn.modelAvailability == nil {
		return nil
	}
	seen := live.conn.modelAvailability.ModelAvailability("")
	if seen.State != session.ModelUnavailable {
		return nil
	}
	return &appwire.Error{
		Code: appwire.CodeModelUnavailable, Message: "This model is temporarily unavailable on the selected provider.",
		Detail: struct {
			Model       string              `json:"model"`
			Provider    string              `json:"provider"`
			RetryAfterS int                 `json:"retry_after_s,omitempty"`
			Fallback    *session.ModelRoute `json:"fallback,omitempty"`
		}{seen.Model, seen.Provider, seen.RetryAfterS, seen.Fallback},
	}
}
