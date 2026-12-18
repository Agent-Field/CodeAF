package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// The saved choice is local, scoped to a connection, machine and person,
// and useless as a credential. A new sign-in needs fresh permission.
func (b *appBackend) fallbackKey(row appFactoryRow, me api.Me, token string) string {
	machine := b.OrgRunnerID()
	if row.Local || machine == "" || me.Mode != api.FactoryTeam || token == "" || me.SessionID == "" || me.Handle == "" || !me.RunnerSessionBinding || !me.PersonalFallback {
		return ""
	}
	digest := sha256.Sum256([]byte(strings.Join([]string{row.ID, machine, me.Handle, me.SessionID, token}, "\x00")))
	return hex.EncodeToString(digest[:])
}

// The caller holds h.mu throughout both preference writes and runner
// election. A delayed restore therefore cannot undo a subsequent switch-off.
func (h *appFactoryHub) saveFallbackLocked(id, key string) error {
	for i, row := range h.rows {
		if row.ID != id {
			continue
		}
		if row.Fallback == key {
			return nil
		}
		h.rows[i].Fallback = key
		if err := h.save(); err != nil {
			h.rows[i].Fallback = row.Fallback
			return err
		}
		return nil
	}
	return appwire.Errorf(appwire.CodeNotFound, "the Factory was disconnected")
}

func (b *appBackend) FactoryRunnerFallback(ctx context.Context, id string, enabled *bool) (appwire.FactoryRunnerFallback, error) {
	var out appwire.FactoryRunnerFallback
	h := b.factoryHub()
	row, token, err := h.credentialed(ctx, id)
	if err != nil {
		return out, err
	}
	if enabled != nil && !*enabled {
		out.Allowed = true
		return out, h.disableRunner(ctx, row, token, b.OrgRunnerID())
	}
	var me api.Me
	if err := h.readWithCredential(ctx, row, token, "/v1/me", appFactorySmall, &me); err != nil {
		return out, err
	}
	key := b.fallbackKey(row, me, token)
	out.Allowed = key != ""
	if enabled == nil {
		out.Enabled = out.Allowed && h.savedRow(row).Fallback == key
		return out, nil
	}
	if !out.Allowed {
		return out, appwire.Errorf(appwire.CodeForbidden, "this Factory does not allow personal fallback for the current sign-in")
	}
	_, err = h.startRegisteredRunner(ctx, row, token, me, key, false)
	out.Enabled = err == nil
	return out, err
}

// Caller holds runnerMu. Release mu before waiting for the worker or contacting Factory.
func (h *appFactoryHub) clearRunnerConsent(row appFactoryRow, token string) (*appRegisteredRunner, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if row.Local || token == "" || h.tokenLocked(row.ID) != token {
		return nil, appwire.Errorf(appwire.CodeSignedOut, "sign in to this Factory")
	}
	if err := h.saveFallbackLocked(row.ID, ""); err != nil {
		return nil, err
	}
	return h.registeredRunner, nil
}

// Clear local consent first. Even if the Factory went offline, the worker
// stops and cannot return on a later launch. The release retires its old
// slot credentials immediately instead of waiting for presence to expire.
func (h *appFactoryHub) disableRunner(ctx context.Context, row appFactoryRow, token, machine string) error {
	h.runnerMu.Lock()
	defer h.runnerMu.Unlock()
	active, err := h.clearRunnerConsent(row, token)
	if err != nil {
		return err
	}
	if active != nil && active.factory == row.ID && active.credential == sha256.Sum256([]byte(token)) {
		active.cancel()
		select {
		case <-active.done:
		case <-ctx.Done():
			return appwire.Errorf(appwire.CodeBusy, "this computer is off and the previous runner is stopping")
		}
	}
	response, err := h.send(ctx, row.URL, token, http.MethodPost, api.RunnerReleasePath, api.RunnerRelease{Machine: machine}, appFactorySmall, nil)
	if err != nil || response.status != http.StatusOK {
		return appwire.Errorf(appwire.CodeUnreachable, "this computer is off, but Factory did not confirm the roster change")
	}
	return nil
}
