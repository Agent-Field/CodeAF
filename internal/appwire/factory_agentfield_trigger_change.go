package appwire

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
)

const FeatureFactoryAgentFieldTriggerChange = "factory.agentfield_change_trigger"

// AgentFieldTriggerChanges limits edits to the filter and whether it runs.
type AgentFieldTriggerChanges struct {
	EventTypes *[]string `json:"event_types,omitempty"`
	Enabled    *bool     `json:"enabled,omitempty"`
}

type FactoryAgentFieldChangeTriggerParams struct {
	Factory  string                    `json:"factory"`
	Trigger  string                    `json:"trigger"`
	Revision string                    `json:"revision"`
	Viewer   string                    `json:"viewer"`
	Remove   bool                      `json:"remove,omitempty"`
	Changes  *AgentFieldTriggerChanges `json:"changes,omitempty"`
}

type FactoryAgentFieldTriggerChanger interface {
	FactoryAgentFieldChangeTrigger(context.Context, FactoryAgentFieldChangeTriggerParams) (FactoryRef, error)
}

func CheckAgentFieldChangeTrigger(p FactoryAgentFieldChangeTriggerParams) (FactoryAgentFieldChangeTriggerParams, error) {
	id, err := factoryID(strings.TrimSpace(p.Factory))
	if err != nil {
		return p, err
	}
	p.Factory = id
	p.Trigger = strings.TrimSpace(p.Trigger)
	if len(p.Revision) != 64 {
		return p, Errorf(CodeBadParams, "read the trigger's current version first")
	}
	if _, err := hex.DecodeString(p.Revision); err != nil {
		return p, Errorf(CodeBadParams, "read the trigger's current version first")
	}
	if p.Trigger == "" || len(p.Trigger) > 128 || strings.Trim(p.Trigger, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != "" {
		return p, Errorf(CodeBadParams, "choose a trigger from this factory")
	}
	if strings.TrimSpace(p.Viewer) == "" || len(p.Viewer) > 128 {
		return p, Errorf(CodeBadParams, "sign in as the factory's operator")
	}
	if p.Remove == (p.Changes != nil) {
		return p, Errorf(CodeBadParams, "choose one trigger change or removal")
	}
	if p.Changes == nil {
		return p, nil
	}
	changes := *p.Changes
	if changes.EventTypes == nil && changes.Enabled == nil {
		return p, Errorf(CodeBadParams, "choose whether the trigger runs or which events it accepts")
	}
	if changes.EventTypes != nil {
		events := *changes.EventTypes
		checked, err := CheckAgentFieldTriggerAdd(FactoryAgentFieldTriggerAddParams{Factory: id, Source: "trigger", EventTypes: events})
		if err != nil {
			return p, err
		}
		if len(events) != len(checked.EventTypes) {
			return p, Errorf(CodeBadParams, "event types cannot be blank")
		}
		events = slices.Clone(checked.EventTypes)
		if events == nil {
			events = []string{}
		}
		changes.EventTypes = &events
	}
	p.Changes = &changes
	return p, nil
}

func init() {
	methods[FeatureFactoryAgentFieldTriggerChange] = shaped[FactoryAgentFieldChangeTriggerParams, FactoryRef](func(e Engine, raw json.RawMessage) (*FactoryRef, error) {
		a, ok := e.(FactoryAgentFieldTriggerChanger)
		if _, isFactory := e.(Factory); !ok || !isFactory {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot change existing AgentField triggers")
		}
		var p FactoryAgentFieldChangeTriggerParams
		if err := decodeStrict(FeatureFactoryAgentFieldTriggerChange, raw, &p); err != nil {
			return nil, Errorf(CodeBadParams, "choose one trigger and send only its event filter, enabled state, or removal")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := a.FactoryAgentFieldChangeTrigger(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
