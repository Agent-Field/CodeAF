package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/agentfield"
)

var _ appwire.FactoryAgentFieldTriggerChanger = (*appBackend)(nil)

// The control plane advances UpdatedAt when it updates config. Leave config and
// the signing variable out of the revision, along with rolling activity counts.
func agentFieldTriggerRevision(s agentfield.Settings, t agentfield.Trigger) string {
	if t.TargetNodeID != s.NodeID || t.TargetReasoner != agentfield.ReasonerIntake || t.ManagedBy != "ui" || t.UpdatedAt == nil || t.UpdatedAt.IsZero() {
		return ""
	}
	t.Config, t.SecretEnvVar = nil, ""
	t.EventCount24h, t.Failed24h, t.LastEventAt = 0, 0, nil
	raw, _ := json.Marshal(t)
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(s.URL+"\x00"), raw...)))
}

func (b *appBackend) FactoryAgentFieldChangeTrigger(ctx context.Context, p appwire.FactoryAgentFieldChangeTriggerParams) (appwire.FactoryRef, error) {
	none := appwire.FactoryRef{}
	p, err := appwire.CheckAgentFieldChangeTrigger(p)
	if err != nil {
		return none, err
	}
	h := b.factoryHub()
	release, err := h.claimAdmin(p.Factory)
	if err != nil {
		return none, err
	}
	defer release()
	who, err := b.heldWho(ctx, p.Factory)
	if err != nil {
		return none, err
	}
	if !who.me.Operator {
		return none, appwire.Errorf(appwire.CodeForbidden, "only the operator can change AgentField triggers")
	}
	if who.me.Handle != p.Viewer {
		return none, appwire.Errorf(appwire.CodeConflict, "the signed-in operator changed; ask for a fresh approval")
	}
	client, settings, err := b.agentFieldClient(p.Factory)
	if err != nil {
		return none, err
	}
	list, err := client.Triggers(ctx, settings.NodeID)
	if err != nil {
		return none, agentFieldWireError(err)
	}
	i := slices.IndexFunc(list, func(t agentfield.Trigger) bool { return t.ID == p.Trigger })
	if i < 0 || agentFieldTriggerRevision(settings, list[i]) != p.Revision {
		return none, appwire.Errorf(appwire.CodeConflict, "the trigger changed or is gone; ask for a fresh approval")
	}
	if p.Changes != nil && p.Changes.EventTypes != nil && len(*p.Changes.EventTypes) > 0 {
		sources, err := client.Sources(ctx)
		if err != nil {
			return none, agentFieldWireError(err)
		}
		src, ok := agentFieldSourceNamed(sources, list[i].SourceName)
		if !ok {
			return none, appwire.Errorf(appwire.CodeConflict, "the trigger's source is no longer available")
		}
		offered := agentFieldEventTypes(src.EventTypes)
		for _, event := range *p.Changes.EventTypes {
			if len(offered) > 0 && !slices.Contains(offered, event) {
				return none, appwire.Errorf(appwire.CodeBadParams, "choose events from the trigger's source")
			}
		}
	}
	current, currentSettings, err := b.agentFieldClient(p.Factory)
	if err != nil || currentSettings != settings || current.Key != client.Key || !h.callerIs(p.Factory, who.token) {
		return none, appwire.Errorf(appwire.CodeConflict, "the connection changed; ask for a fresh approval")
	}
	if p.Remove {
		err = client.RemoveTrigger(ctx, p.Trigger)
	} else {
		err = client.EditTrigger(ctx, p.Trigger, p.Changes.EventTypes, p.Changes.Enabled)
	}
	if errors.Is(err, agentfield.ErrUnreachable) {
		return none, appwire.Errorf(appwire.CodeUncertain, "AgentField did not answer; read the trigger before trying again")
	}
	if err != nil {
		return none, appwire.Errorf(appwire.CodeBadParams, "AgentField refused the trigger change")
	}
	return appwire.FactoryRef{Factory: p.Factory}, nil
}
