package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// WHAT A START OF A HOSTED CHAT ALREADY DID OUTLASTS THIS PROCESS. A create
// whose answer was lost, and a first message whose answer was lost on a
// session host that keeps no message ids, are both things only this app knew
// it had tried. Kept only in memory, a restart forgot them, and the next try
// made a second chat or ran the first message twice. So both are kept in the
// app's own file (appStateFile.HostedCreates, HostedFirstSends) for seven
// days, at most appHostedKeptMax of each, oldest dropped first.
//
// A START IS THE SIGNED-IN CALLER'S OWN. The organization's server keeps a
// create key for the caller who sent it, so this app keeps each start under
// the organization, its address and the account its sign-in names (GET
// /v1/me, asked as the start is tried): another account signed in on the same
// connection never finds, adopts or is held back by an earlier account's
// start, and a refreshed sign-in for the same account still finds its own.
//
// A START AN EARLIER BUILD KEPT FOR NO ACCOUNT KEEPS ITS UNCERTAINTY. A build
// before starts were kept per account kept each under the organization and
// its operation alone, so a profile that ran it may still hold a start whose
// create's answer was lost, or whose chat was made and never given to the
// window. Who tried it is unknown, so its chat is never opened from it, and
// whether the server was sent its key is unknown too. A try of the same
// operation with no start of its own is held as the earlier start would have
// held it on a server that keeps no keys: one whose chat was made, outright,
// until the person chooses to start a new chat (resend); one whose create's
// answer was lost, while the signed-in account's own list shows a chat made
// since it began (hostedCreateMayBeMade). It is never written again, and goes
// at its seven days with the rest.
//
// A KEY THE SERVER NEVER SAW ANSWERS NOTHING. A server that gained create keys
// since a start's lost try was sent without one (or a resend, sent under a key
// of its own) has no chat under the start's key, and would make another. So a
// lost try is kept with whether the server was sent the start's own key
// (Keyed; a start an earlier build kept says nothing, and was not), and one
// that was not is asked of the list first, wherever the server keeps keys now.

const (
	appHostedKeep    = 7 * 24 * time.Hour
	appHostedKeptMax = 512
	// appHostedCreateSlack is how much earlier than a lost create's own start
	// a chat in the server's list may say it was made and still be that one:
	// the server's clock and this computer's are not the same clock.
	appHostedCreateSlack = 2 * time.Minute
)

// appHostedCreate is one start of a hosted chat: what it asked for, when it
// began, whether its last try was sent under the start's own key, and the
// chat it made once that is known.
type appHostedCreate struct {
	Chat       string    `json:"chat,omitempty"`
	Workstream string    `json:"workstream,omitempty"`
	Model      string    `json:"model,omitempty"`
	ClientID   string    `json:"client_id,omitempty"`
	Started    time.Time `json:"started"`
	Keyed      bool      `json:"keyed,omitempty"`
}

// sameAsk is whether a try asks for what the start it is filed under asked.
func (c appHostedCreate) sameAsk(ask appwire.CreateAsk) bool {
	return c.Workstream == ask.Workstream && c.Model == ask.Model && c.ClientID == ask.ClientID
}

// appHostedFirstSend is a first message sent to a hosted chat on a session
// host that keeps no message ids: it may have arrived (Sent false) or did
// (Sent true). Either way it is never sent again on its own.
type appHostedFirstSend struct {
	At   time.Time `json:"at"`
	Sent bool      `json:"sent,omitempty"`
}

// appHostedOperation is the name of the start ask belongs to: its operation,
// or its client id; "" for a create with no first message, which has nothing
// to repeat.
func appHostedOperation(ask appwire.CreateAsk) (string, error) {
	if ask.ClientID == "" {
		return "", nil
	}
	op := strings.TrimSpace(ask.Operation)
	if op == "" {
		op = ask.ClientID
	}
	if len(op) > 200 || strings.IndexFunc(op, func(c rune) bool { return c < 0x21 || c > 0x7e }) >= 0 {
		return "", appwire.Errorf(appwire.CodeBadParams, "operation must be at most 200 printable characters with no spaces")
	}
	return op, nil
}

// appHostedPrune drops what is past its seven days, then the oldest past the cap.
func appHostedPrune[V any](rows map[string]V, at func(V) time.Time, now time.Time) {
	for key, row := range rows {
		if now.Sub(at(row)) >= appHostedKeep {
			delete(rows, key)
		}
	}
	if len(rows) <= appHostedKeptMax {
		return
	}
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b string) int { return at(rows[a]).Compare(at(rows[b])) })
	for _, key := range keys[:len(keys)-appHostedKeptMax] {
		delete(rows, key)
	}
}

// appHostedCaller is the account a start is kept for: the organization's
// address and the handle its sign-in names there, hashed, so the app's file
// names no person.
type appHostedCaller string

// hostedCaller is who door's sign-in is on its server, as GET /v1/me names
// it. A server that cannot say leaves the start untried: nothing is made.
func (b *appBackend) hostedCaller(ctx context.Context, door *orgDoor) (appHostedCaller, error) {
	var me struct {
		Handle string `json:"handle"`
	}
	if err := door.call(ctx, http.MethodGet, "/v1/me", &me); err != nil {
		return "", appHostedDoorError(door, err)
	}
	sum := sha256.Sum256([]byte(door.base + "\x00" + factory.NormalizeHandle(me.Handle)))
	return appHostedCaller(hex.EncodeToString(sum[:16])), nil
}

func appHostedCreateKey(org string, who appHostedCaller, op string) string {
	return org + "/" + string(who) + "/" + op
}
func appHostedFirstSendKey(chat, id string) string { return chat + "/" + id }

// hostedCreateOf is the kept start of org's operation op, tried as who.
func (b *appBackend) hostedCreateOf(org string, who appHostedCaller, op string) (appHostedCreate, bool) {
	var row appHostedCreate
	var found bool
	_ = b.state.read(func(f *appStateFile) { row, found = f.HostedCreates[appHostedCreateKey(org, who, op)] })
	return row, found
}

// hostedLegacyCreateOf is the start of org's operation op an earlier build
// kept for no account (under org/op), while it is within its seven days. An
// operation that begins as a kept account does (32 hex digits, then a slash)
// would read another account's start as that one, so it has none.
func (b *appBackend) hostedLegacyCreateOf(org, op string) (appHostedCreate, bool) {
	if head, _, ok := strings.Cut(op, "/"); ok && len(head) == 32 {
		if _, err := hex.DecodeString(head); err == nil {
			return appHostedCreate{}, false
		}
	}
	var row appHostedCreate
	var found bool
	_ = b.state.read(func(f *appStateFile) { row, found = f.HostedCreates[org+"/"+op] })
	if !found || b.now().Sub(row.Started) >= appHostedKeep {
		return appHostedCreate{}, false
	}
	return row, true
}

// keepHostedCreate keeps (or, with forget, drops) the start of org's
// operation op, tried as who. A file that cannot be written leaves the start
// unkept: it costs a later try the check it would have had, and is never a
// reason to refuse this one.
func (b *appBackend) keepHostedCreate(org string, who appHostedCaller, op string, row appHostedCreate, forget bool) {
	now := b.now()
	_ = b.state.write(func(f *appStateFile) error {
		if f.HostedCreates == nil {
			f.HostedCreates = map[string]appHostedCreate{}
		}
		if forget {
			delete(f.HostedCreates, appHostedCreateKey(org, who, op))
		} else {
			f.HostedCreates[appHostedCreateKey(org, who, op)] = row
		}
		appHostedPrune(f.HostedCreates, func(c appHostedCreate) time.Time { return c.Started }, now)
		return nil
	})
}

// noteHostedFirstSend keeps that chat's first message under clientID went
// out (sent false: it may have arrived; true: it did), or forgets it.
func (b *appBackend) noteHostedFirstSend(chat, clientID string, sent, forget bool) {
	key := appHostedFirstSendKey(chat, clientID)
	now := b.now()
	err := b.state.write(func(f *appStateFile) error {
		if f.HostedFirstSends == nil {
			f.HostedFirstSends = map[string]appHostedFirstSend{}
		}
		if forget {
			delete(f.HostedFirstSends, key)
		} else {
			f.HostedFirstSends[key] = appHostedFirstSend{At: now, Sent: sent}
		}
		appHostedPrune(f.HostedFirstSends, func(s appHostedFirstSend) time.Time { return s.At }, now)
		return nil
	})
	// The file is the record; memory stands in for it only when the file
	// cannot be written, so the same process still never sends twice.
	b.locked(func() {
		if b.hostedUnsure == nil {
			b.hostedUnsure = map[string]bool{}
		}
		switch {
		case forget:
			delete(b.hostedUnsure, key)
		case err != nil:
			b.hostedUnsure[key] = true
		}
	})
}

// hostedFirstSendOf is whether this app sent chat's first message under
// clientID to a host that keeps no ids, and whether it saw it arrive.
func (b *appBackend) hostedFirstSendOf(chat, clientID string) (known, sent bool) {
	key := appHostedFirstSendKey(chat, clientID)
	_ = b.state.read(func(f *appStateFile) {
		row, ok := f.HostedFirstSends[key]
		known, sent = ok, row.Sent
	})
	b.locked(func() { known = known || b.hostedUnsure[key] })
	return known, sent
}

// appHostedRefusedOutright is whether a create the server answered made
// nothing: a refusal it gave in its own words before any chat existed. A
// create that timed out, was lost or failed on the server's side may have
// made its chat.
func appHostedRefusedOutright(err error) bool {
	var call *orgDoorError
	if !errors.As(err, &call) {
		return false
	}
	switch call.status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return false
	}
	return call.status >= 400 && call.status < 500
}

// hostedCreateMayBeMade checks, on a server that keeps no create keys, that a
// start whose earlier create may have made its chat did not: the person's own
// list shows no chat made since that create began that no other start of
// this app made. Otherwise nothing is made, and the person is asked to look.
func (b *appBackend) hostedCreateMayBeMade(ctx context.Context, door *orgDoor, started time.Time) error {
	var list struct {
		Sessions []appHostedRow `json:"sessions"`
	}
	if err := door.call(ctx, http.MethodGet, orgSessionsPath, &list); err != nil {
		return appHostedDoorError(door, err)
	}
	known := map[string]bool{}
	_ = b.state.read(func(f *appStateFile) {
		for _, row := range f.HostedCreates {
			known[row.Chat] = row.Chat != ""
		}
	})
	for _, row := range list.Sessions {
		if appwire.ValidHostedSessionID(row.ID) && !known[row.ID] && !row.Created.IsZero() && !row.Created.Before(started.Add(-appHostedCreateSlack)) {
			return appHostedCreateUnconfirmed(door)
		}
	}
	return nil
}

// appHostedCreateUnconfirmed holds a start an earlier try may already have
// made a chat for: nothing is made until the person chooses to start a new
// one (resend).
func appHostedCreateUnconfirmed(door *orgDoor) error {
	return &appwire.Error{Code: appwire.CodeUncertain,
		Message: door.host + " may already have made this chat. Look in your chats before you start it again, or start a new one.",
		Detail:  appwire.HostedCreateUnconfirmed{Reason: appwire.ReasonHostedCreateUnconfirmed}}
}

// appHostedFeatures is what the organization's server lists in GET
// /v1/features; nothing for a server older than the route.
func appHostedFeatures(ctx context.Context, door *orgDoor) ([]string, error) {
	var features api.Features
	if err := door.call(ctx, http.MethodGet, appFactoryFeaturesRoute, &features); err != nil {
		var call *orgDoorError
		if !errors.As(err, &call) || call.status != http.StatusNotFound {
			return nil, appHostedDoorError(door, err)
		}
	}
	return features.Features, nil
}

// appHostedMovedBeforeSend is whether a first message was refused because the
// chat was no longer filed where it was written for
// (api.FeatureOrgHostedFirstTurnPlace).
func appHostedMovedBeforeSend(err error) bool {
	return err != nil && strings.Contains(err.Error(), api.HostedFirstTurnMoved)
}
