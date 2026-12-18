package main

import (
	"context"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/redact"
	"github.com/Agent-Field/codeaf/internal/trace"
)

// ── THE SIGN-INS THE APP KEEPS (internal/appwire/factory_sessions.go) ──────
//
// The hub holds a team factory's sign-in in memory. What the app should keep
// for the next launch is queued here, one change per connection with the
// latest winning, and the app's core drains it with factory.sessions_take
// after factory.sessions_changed says there is something to take. The
// machine's own factory is never queued: its key is made again at every start.

var _ appwire.FactorySessionKeeper = (*appBackend)(nil)

// keptChange is one queued change and when it was queued.
type keptChange struct {
	change appwire.FactorySessionChange
	at     time.Time
}

// keepSessionLocked queues id's sign-in to be kept. Callers hold h.mu.
func (h *appFactoryHub) keepSessionLocked(id, url string, s appFactorySession) {
	if id == appLocalID || url == "" || s.token == "" {
		return
	}
	c := appwire.FactorySessionChange{Factory: id, URL: url, Token: s.token, Device: h.devices[id]}
	if !s.expires.IsZero() {
		at := s.expires
		c.Expires = &at
	}
	h.queueLocked(c)
}

// forgetKeptLocked queues id's kept sign-in to be removed. The device token
// stays: signing out does not make this machine a stranger, so the change
// still carries it. Callers hold h.mu.
func (h *appFactoryHub) forgetKeptLocked(id string) {
	if id == appLocalID {
		return
	}
	if active := h.registeredRunner; active != nil && active.factory == id {
		active.cancel()
	}
	// Revocation invalidates the key even if the local disk is unavailable.
	_ = h.saveFallbackLocked(id, "")
	h.queueLocked(appwire.FactorySessionChange{Factory: id, Removed: true, Device: h.devices[id]})
}

// forgetDeviceLocked queues id's kept sign-in and device token to be removed,
// for a connection that is gone. Callers hold h.mu.
func (h *appFactoryHub) forgetDeviceLocked(id string) {
	if id == appLocalID {
		return
	}
	h.queueLocked(appwire.FactorySessionChange{Factory: id, Removed: true, DeviceRemoved: true})
}

// holdDeviceLocked keeps the trusted-device token a factory handed this
// machine, as a secret. An empty token changes nothing. Callers hold h.mu and
// queue the change that carries it (keepSessionLocked).
func (h *appFactoryHub) holdDeviceLocked(id, token string) {
	if token == "" || id == appLocalID {
		return
	}
	redact.Register(token)
	trace.Secret(token)
	if h.devices == nil {
		h.devices = map[string]string{}
	}
	h.devices[id] = token
}

// deviceFor is the device token held for id, or "", and whether something
// keeps device tokens, so a sign-in may ask for a new one.
func (h *appFactoryHub) deviceFor(id string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.devices[id], h.keeper
}

// keepsDevices is whether something keeps device tokens (appFactoryHub.keeper).
func (h *appFactoryHub) keepsDevices() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.keeper
}

func (h *appFactoryHub) queueLocked(c appwire.FactorySessionChange) {
	if h.closed {
		return
	}
	now := h.now()
	kept := h.kept[:0]
	for _, k := range h.kept {
		if k.change.Factory == c.Factory && k.change.DeviceRemoved && c.Device == "" {
			// A later change does not undo the device's removal it replaces.
			c.DeviceRemoved = true
		}
		if k.change.Factory != c.Factory && now.Sub(k.at) < appwire.FactorySessionsTakeLife {
			kept = append(kept, k)
		}
	}
	// A FULL QUEUE DROPS ITS OLDEST SIGN-IN TO KEEP, never a removal: a removal
	// lost would leave a dead item kept, and a lost keep only costs a sign-in.
	if len(kept) >= appwire.FactorySessionsMost {
		drop := 0
		for i, k := range kept {
			if !k.change.Removed {
				drop = i
				break
			}
		}
		kept = append(kept[:drop], kept[drop+1:]...)
	}
	h.kept = append(kept, keptChange{change: c, at: now})
	// The announcement carries nothing, so it may go after the lock is let go.
	if emit := h.keptChanged; emit != nil {
		guard.Go("app/factory sessions changed", emit)
	}
}

// FactorySessionsTake drains the changes not yet taken and not yet expired.
func (b *appBackend) FactorySessionsTake(context.Context) (appwire.FactorySessionsTaken, error) {
	h := b.factoryHub()
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	out := appwire.FactorySessionsTaken{Changes: []appwire.FactorySessionChange{}}
	for _, k := range h.kept {
		if now.Sub(k.at) < appwire.FactorySessionsTakeLife {
			out.Changes = append(out.Changes, k.change)
		}
	}
	h.kept = nil
	return out, nil
}

// FactorySessionsStore is the core saying whether it can keep secrets.
func (b *appBackend) FactorySessionsStore(_ context.Context, p appwire.FactorySessionsStoreParams) error {
	h := b.factoryHub()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.keeper = p.CanKeep
	return nil
}

// FactorySessionRestore takes back a sign-in the app kept, for a saved
// connection at the same address that is not this machine's own factory. It is
// not queued to be kept again, and a refusal later forgets it once.
func (b *appBackend) FactorySessionRestore(ctx context.Context, p appwire.FactorySessionRestoreParams) (appwire.FactorySessionRestored, error) {
	running := b.resumeHostedOrgs(ctx)
	h := b.factoryHub()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return appwire.FactorySessionRestored{}, appwire.Errorf(appwire.CodeClosed, "the engine is stopping")
	}
	if err := h.load(); err != nil {
		return appwire.FactorySessionRestored{}, err
	}
	if p.Factory == appLocalID {
		return appwire.FactorySessionRestored{}, nil
	}
	s := appFactorySession{token: p.Token, restored: true}
	if p.Expires != nil {
		s.expires = *p.Expires
		if !h.now().Before(s.expires) {
			// A dead sign-in is not kept; its device still may be.
			s.token = ""
		}
	}
	if s.token == "" && p.Device == "" {
		return appwire.FactorySessionRestored{}, nil
	}
	for _, row := range h.rows {
		if row.ID != p.Factory || row.Local {
			continue
		}
		if row.URL != p.URL || (row.Hosted && !running[row.ID]) {
			return appwire.FactorySessionRestored{}, nil
		}
		// A device or sign-in made in this run is newer than one kept from the
		// last.
		if h.devices[row.ID] == "" {
			h.holdDeviceLocked(row.ID, p.Device)
		}
		if s.token != "" {
			redact.Register(s.token)
			trace.Secret(s.token)
			if h.tokenLocked(row.ID) == "" {
				h.sessions[row.ID] = s
				if row.Fallback != "" {
					guard.Go("app/restore personal runner", func() {
						verify, cancel := context.WithTimeout(context.Background(), 15*time.Second)
						defer cancel()
						_, _ = b.FactoryMe(verify, row.ID)
					})
				}
			}
		}
		return appwire.FactorySessionRestored{Kept: true}, nil
	}
	return appwire.FactorySessionRestored{}, nil
}

// refused is [appFactoryHub.refusedLocked] for a caller that does not hold h.mu.
func (h *appFactoryHub) refused(id, token string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refusedLocked(id, token)
}

// refusedLocked forgets a restored sign-in the factory refused, if it is still
// token, so a sign-in kept from an earlier launch that has died reads signed
// out once, is removed from the app's keeping, and is never sent again. A
// sign-in made in this run is left as it always was. Callers hold h.mu.
func (h *appFactoryHub) refusedLocked(id, token string) {
	if s, ok := h.sessions[id]; ok && s.restored && s.token == token && token != "" {
		delete(h.sessions, id)
		h.dropHeldLocked(id)
		h.forgetKeptLocked(id)
	}
}
