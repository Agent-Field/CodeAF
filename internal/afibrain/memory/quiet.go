package memory

// quiet.go is learning from dismissals (procedural memory, AFI-ARCHITECTURE
// §4): dismissing a thread records a suppress policy for its kind and
// sender; after QuietAfterDismissals of them inside QuietWindow, a new
// thread of that kind from that sender is filed silently.

import (
	"context"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// ActionThreadShow is the action a dismissal teaches about: showing a new
// thread of a kind from a sender. Match holds "kind" and "sender".
const ActionThreadShow = "thread_show"

// Learning thresholds: this many dismissals of one kind from one sender
// inside the window quiet the next one.
const (
	QuietAfterDismissals = 2
	QuietWindow          = 28 * 24 * time.Hour
)

// Sender is the address an actor ("Name <a@b>") reduces to, lowercased; a
// bare handle or name stays as it is.
func Sender(actor string) string {
	a := strings.TrimSpace(actor)
	if i := strings.LastIndex(a, "<"); i >= 0 {
		a = strings.TrimSuffix(strings.TrimSpace(a[i+1:]), ">")
	}
	return strings.ToLower(strings.TrimSpace(a))
}

// DismissPolicy is the policy one dismissal records: suppress showing this
// kind from this sender. Recording it again climbs its count; its SeenAt
// holds when.
func DismissPolicy(kind afibrain.Kind, sender string) store.Policy {
	return store.Policy{ActionType: ActionThreadShow,
		Match:  map[string]string{"kind": string(kind), "sender": Sender(sender)},
		Effect: store.EffectSuppress, Origin: store.PolicyDismissal}
}

// Quiet reports whether a new thread of kind from any of actors should be
// filed silently: the person dismissed that kind from that sender at least
// QuietAfterDismissals times inside QuietWindow before now. Pure.
func Quiet(policies []store.Policy, kind afibrain.Kind, actors []string, now time.Time) bool {
	senders := map[string]bool{}
	for _, a := range actors {
		if s := Sender(a); s != "" {
			senders[s] = true
		}
	}
	for _, p := range policies {
		if p.ActionType != ActionThreadShow || p.Effect != store.EffectSuppress || p.Origin != store.PolicyDismissal ||
			p.Match["kind"] != string(kind) || !senders[p.Match["sender"]] {
			continue
		}
		n := 0
		for _, at := range p.SeenAt {
			if !at.After(now) && now.Sub(at) <= QuietWindow {
				n++
			}
		}
		if n >= QuietAfterDismissals {
			return true
		}
	}
	return false
}

// Quieted reads the person's dismissal policies and applies Quiet.
func Quieted(ctx context.Context, st *store.Store, scope afibrain.Scope, kind afibrain.Kind, actors []string, now time.Time) (bool, error) {
	ps, err := st.PoliciesFor(ctx, scope, ActionThreadShow)
	if err != nil {
		return false, err
	}
	return Quiet(ps, kind, actors, now), nil
}
