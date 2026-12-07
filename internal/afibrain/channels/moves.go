package channels

import (
	"context"
	"sort"
	"strings"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// Policy memory about channels, written by the facade (the person's acts)
// and read by the runner (placement, naming, merges). Both go through the
// helpers below, so there is one shape.
const (
	// ActionThreadMove records that the person moved a thread of a kind,
	// from an actor (or sender domain), into a channel. Match holds "kind",
	// "channel" and "actor" or "domain".
	ActionThreadMove = "thread_move"
	// ActionChannelRename records that the person named a channel (Match
	// "channel"); no automatic rename or merge may touch it.
	ActionChannelRename = "channel_rename"
	// MoveHome is the channel a move records for "back to the home chat".
	MoveHome = "home"
)

// ActorAddress reduces "Name <a@b>" to "a@b", lowercased, so actors compare
// by address.
func ActorAddress(actor string) string {
	a := strings.TrimSpace(actor)
	if i := strings.LastIndex(a, "<"); i >= 0 {
		a = strings.TrimSuffix(strings.TrimSpace(a[i+1:]), ">")
	}
	return strings.ToLower(strings.TrimSpace(a))
}

// MovePolicy is the explicit policy a person's move records: kind, the
// thread's first actor by address, and the channel (MoveHome for none).
func MovePolicy(kind ab.Kind, actor, channelID string) store.Policy {
	if channelID == "" {
		channelID = MoveHome
	}
	return store.Policy{ActionType: ActionThreadMove,
		Match:  map[string]string{"kind": string(kind), "actor": ActorAddress(actor), "channel": channelID},
		Effect: store.EffectAct, Origin: store.PolicyExplicit}
}

// LearnedMoves reads the person's moves back, oldest first (Place lets the
// latest win). Only explicit act policies count, only the latest per kind
// and actor (or domain), and a move back to the home chat cancels the
// earlier ones, so it is left out.
func LearnedMoves(ctx context.Context, st *store.Store, scope ab.Scope) ([]LearnedMove, error) {
	ps, err := st.PoliciesFor(ctx, scope, ActionThreadMove)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(ps, func(i, j int) bool {
		if !ps[i].UpdatedAt.Equal(ps[j].UpdatedAt) {
			return ps[i].UpdatedAt.Before(ps[j].UpdatedAt)
		}
		return ps[i].ID < ps[j].ID
	})
	latest := map[string]store.Policy{}
	var order []string
	for _, p := range ps {
		if p.Origin != store.PolicyExplicit || p.Effect != store.EffectAct || p.Match["kind"] == "" {
			continue
		}
		key := p.Match["kind"] + "\x00" + ActorAddress(p.Match["actor"]) + "\x00" + strings.ToLower(p.Match["domain"])
		if _, ok := latest[key]; ok {
			order = without(order, key)
		}
		latest[key] = p
		order = append(order, key)
	}
	var out []LearnedMove
	for _, key := range order {
		p := latest[key]
		if p.Match["channel"] == "" || p.Match["channel"] == MoveHome {
			continue
		}
		out = append(out, LearnedMove{Kind: ab.Kind(p.Match["kind"]), Actor: ActorAddress(p.Match["actor"]),
			Domain: strings.ToLower(p.Match["domain"]), ChannelID: p.Match["channel"]})
	}
	return out, nil
}

// RenamePolicy is the explicit policy a person's rename records.
func RenamePolicy(channelID string) store.Policy {
	return store.Policy{ActionType: ActionChannelRename, Match: map[string]string{"channel": channelID},
		Effect: store.EffectSuppress, Origin: store.PolicyExplicit}
}

// RenamedByYou is the set of channel ids the person named.
func RenamedByYou(ctx context.Context, st *store.Store, scope ab.Scope) (map[string]bool, error) {
	ps, err := st.PoliciesFor(ctx, scope, ActionChannelRename)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, p := range ps {
		if p.Origin == store.PolicyExplicit && p.Match["channel"] != "" {
			out[p.Match["channel"]] = true
		}
	}
	return out, nil
}

func without(keys []string, key string) []string {
	out := keys[:0]
	for _, k := range keys {
		if k != key {
			out = append(out, k)
		}
	}
	return out
}
