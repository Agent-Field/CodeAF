package main

// ── codeaf app: USERNAME + PASSWORD ON AN ATTACHED ORGANIZATION ─────────────
//
// The engine's half of appwire.FactoryPassword. A sign-up or a reset goes
// through the factory's /v1/factory-access exactly as an access link's GitHub
// sign-in does (accessWith), and a sign-in again goes to /v1/auth/password.
// Every session the factory grants is held the way access() holds one: in
// h.sessions, kept for the app's core by keepSessionLocked, and never put in
// an answer.
//
// THE PASSWORD IS REGISTERED WITH redact AND trace THE MOMENT IT ARRIVES, so
// any line any part of this process writes afterwards has it taken out; it is
// held only for the one request, and no error here is built from it.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/redact"
	"github.com/Agent-Field/codeaf/internal/trace"
)

var _ appwire.FactoryPassword = (*appBackend)(nil)

// appSignInMiss is how long a factory whose /v1/about could not be read is
// left unasked, so a list of unreachable factories does not wait twice.
const appSignInMiss = 30 * time.Second

type appFactorySignInCap struct {
	methods   []string
	unclaimed bool
	expires   time.Time
}

// coverSecret takes a password out of everything this process writes while
// it is being used. It is a passing secret: the latest few stay covered, and
// one under eight bytes is not registered, since it would redact ordinary
// words (the server refuses it anyway; nothing here logs it).
func coverSecret(values ...string) {
	for _, v := range values {
		redact.RegisterPassing(v)
		trace.SecretPassing(v)
	}
}

// signInFor is how a person signs in to origin, from a cached /v1/about.
// nil methods mean the factory has not said, which reads as GitHub only.
func (h *appFactoryHub) signInFor(ctx context.Context, origin string) appFactorySignInCap {
	if caps, ok := h.cachedSignIn(origin); ok {
		return caps
	}
	caps, read := h.readSignIn(ctx, origin)
	h.mu.Lock()
	defer h.mu.Unlock()
	life := appFactoryFlowLife
	if !read || caps.unclaimed {
		// An unclaimed organization can be claimed from anywhere at any
		// moment; ask again soon rather than keep offering a claim.
		life = appSignInMiss
	}
	h.rememberSignInForLocked(origin, caps, life)
	return caps
}

// cachedSignIn is what origin last said about sign-in, while it is fresh.
func (h *appFactoryHub) cachedSignIn(origin string) (appFactorySignInCap, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c, ok := h.signInCaps[origin]
	if !ok || !h.now().Before(c.expires) {
		return appFactorySignInCap{}, false
	}
	return c, true
}

func (h *appFactoryHub) readSignIn(ctx context.Context, origin string) (appFactorySignInCap, bool) {
	r, err := h.send(ctx, origin, "", http.MethodGet, "/v1/about", nil, appFactorySmall, nil)
	if err != nil || r.status != http.StatusOK {
		return appFactorySignInCap{}, false
	}
	var about struct {
		SignIn  []string `json:"sign_in"`
		Claimed *bool    `json:"claimed"`
	}
	if json.Unmarshal(r.body, &about) != nil {
		return appFactorySignInCap{}, false
	}
	return appFactorySignInCap{methods: cleanSignIn(about.SignIn), unclaimed: about.Claimed != nil && !*about.Claimed}, true
}

// cleanSignIn keeps only the three words a client acts on, once each, in order.
func cleanSignIn(in []string) []string {
	if in == nil {
		return nil
	}
	out := []string{}
	for _, m := range in {
		if (m == "passkey" || m == "password" || m == "github") && !containsString(out, m) {
			out = append(out, m)
		}
	}
	return out
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// rememberSignInLocked updates an about entry with an access answer's methods.
// Access answers have no claim status, so they cannot seed the cache. Callers hold h.mu.
func (h *appFactoryHub) rememberSignInLocked(origin string, methods []string) {
	caps, ok := h.signInCaps[origin]
	if !ok || !h.now().Before(caps.expires) {
		return
	}
	caps.methods = cleanSignIn(methods)
	h.rememberSignInForLocked(origin, caps, appFactoryFlowLife)
}

func (h *appFactoryHub) rememberSignInForLocked(origin string, caps appFactorySignInCap, life time.Duration) {
	if h.signInCaps == nil {
		h.signInCaps = map[string]appFactorySignInCap{}
	}
	if _, ok := h.signInCaps[origin]; !ok && len(h.signInCaps) >= appwire.MaxFactoryFlows {
		now := h.now()
		for k, c := range h.signInCaps {
			if !now.Before(c.expires) {
				delete(h.signInCaps, k)
			}
		}
		if len(h.signInCaps) >= appwire.MaxFactoryFlows {
			return
		}
	}
	caps.expires = h.now().Add(life)
	h.signInCaps[origin] = caps
}

func (b *appBackend) FactoryAccessSignUp(ctx context.Context, p appwire.FactoryAccessSignUpParams) (appwire.FactoryAccess, error) {
	coverSecret(p.Password)
	h := b.factoryHub()
	return h.accessWith(ctx, p.Caller, p.Link, api.FactoryAccessRequest{Verb: "sign_up",
		Username: p.Username, Password: p.Password, Name: strings.TrimSpace(p.Name), WantDevice: h.keepsDevices()})
}

func (b *appBackend) FactoryAccessReset(ctx context.Context, p appwire.FactoryAccessResetParams) (appwire.FactoryAccess, error) {
	coverSecret(p.Password)
	h := b.factoryHub()
	return h.accessWith(ctx, p.Caller, p.Link, api.FactoryAccessRequest{Verb: "reset", Password: p.Password, WantDevice: h.keepsDevices()})
}

// passwordFailure is the wire error for a password door's refusal: the
// factory's own sentence, which never names the password.
func passwordFailure(r appFactoryReply) error {
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(r.body, &body)
	words := strings.TrimSpace(redact.Secrets(body.Error))
	if len(words) > 300 {
		words = words[:300]
	}
	var reason struct {
		Reason string `json:"reason"`
	}
	if _ = json.Unmarshal(r.body, &reason); reason.Reason == api.ReasonStepUp {
		return appFactoryFailure(r)
	}
	switch r.status {
	case http.StatusUnauthorized, http.StatusForbidden:
		if words == "" {
			words = "That username and password don't match."
		}
		return appwire.Errorf(appwire.CodeForbidden, "%s", words)
	case http.StatusNotFound:
		return appwire.Errorf(appwire.CodeNotFound, "this organization does not take passwords")
	case http.StatusConflict:
		// The password was changed by another sign-in meanwhile.
		if words == "" {
			words = "Your password was changed meanwhile; sign in again."
		}
		return appwire.Errorf(appwire.CodeConflict, "%s", words)
	}
	return appFactoryFailure(r)
}

func (b *appBackend) FactoryPasswordSignIn(ctx context.Context, p appwire.FactoryPasswordSignInParams) (appwire.FactoryPasswordSignedIn, error) {
	coverSecret(p.Password)
	h := b.factoryHub()
	row, _, err := h.target(p.Factory)
	if err != nil {
		return appwire.FactoryPasswordSignedIn{}, err
	}
	if row.Local || row.ID == appLocalID {
		return appwire.FactoryPasswordSignedIn{}, appwire.Errorf(appwire.CodeConflict, "this machine's own factory has no sign-in")
	}
	// No bearer: the password is the whole proof, and the session it makes
	// replaces whatever this connection held.
	// The device token, when this machine has one, lets the factory count the
	// try by this machine rather than against the username's ceiling.
	// It asks for a new one only when something keeps it.
	device, keeps := h.deviceFor(row.ID)
	r, err := h.send(ctx, row.URL, "", http.MethodPost, "/v1/auth/password",
		api.PasswordSignIn{Username: p.Username, Password: p.Password, Device: device, WantDevice: keeps}, appFactorySmall, nil)
	if err != nil {
		return appwire.FactoryPasswordSignedIn{}, err
	}
	if r.status != http.StatusOK {
		return appwire.FactoryPasswordSignedIn{}, passwordFailure(r)
	}
	var signed api.PasswordSignedIn
	if json.Unmarshal(r.body, &signed) != nil || signed.AccessToken == "" {
		return appwire.FactoryPasswordSignedIn{}, appwire.Errorf(appwire.CodeEngine, "the factory sent an answer this app cannot read")
	}
	h.holdDevice(row.ID, signed.DeviceToken)
	h.holdAt(row.ID, row.URL, signed.AccessToken, time.Duration(signed.ExpiresIn)*time.Second)
	h.touch(row.ID)
	me := signed.Me
	return appwire.FactoryPasswordSignedIn{State: appwire.FactorySignedInState, Me: appwire.NewFactoryMe(me)}, nil
}

func (b *appBackend) FactoryPasswordChange(ctx context.Context, p appwire.FactoryPasswordChangeParams) error {
	coverSecret(p.Current, p.New)
	h := b.factoryHub()
	row, token, err := h.credentialed(ctx, p.Factory)
	if err != nil {
		return err
	}
	if token == "" {
		return appwire.Errorf(appwire.CodeSignedOut, "sign in to this factory")
	}
	r, err := h.send(ctx, row.URL, token, http.MethodPost, "/v1/me/password",
		api.PasswordChange{Current: p.Current, New: p.New, WantDevice: h.keepsDevices()}, appFactorySmall, nil)
	if err != nil {
		// The change may or may not have been made; the person can sign in
		// with whichever password works.
		return appwire.Errorf(appwire.CodeUncertain, "the factory did not confirm the change; try signing in with the new password")
	}
	switch r.status {
	case http.StatusNoContent:
		return nil
	case http.StatusOK:
		// A change revokes every device token of the old password; the answer
		// carries this machine's new one, kept beside the sign-in that stays.
		var changed api.PasswordChanged
		if json.Unmarshal(r.body, &changed) == nil && changed.DeviceToken != "" {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.holdDeviceLocked(row.ID, changed.DeviceToken)
			if s, ok := h.sessions[row.ID]; ok && s.token == token {
				h.keepSessionLocked(row.ID, row.URL, s)
			}
		}
		return nil
	case http.StatusForbidden, http.StatusConflict:
		return passwordFailure(r)
	}
	return appFactoryFailure(r)
}
