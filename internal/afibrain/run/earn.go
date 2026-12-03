package run

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/channels"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// AskChannelCreate is the Ask kind of a channel proposal.
const AskChannelCreate = "channel_create"

// declineOption is the proposal's "no" option.
const declineOption = "Not now"

// earn settles answered channel proposals, then runs channels.Earn over the
// unplaced threads (open threads with no channel, from the last 30 days).
//
// A proposal is asked once, as a channel_create Ask anchored on the most
// recent of its threads: there is no home Topic, and a system "afi" Topic
// would show up as a phantom thread in every list, while the newest thread
// is one the person recognizes and is moved by the answer. Every proposed
// name is remembered (store.ChannelProposal) and never proposed again;
// a "no" is remembered for that area. When channel_create is trusted the
// channel is made at once. When the earned name is an existing channel
// (Proposal.Existing), the threads simply move into it.
func (p *pass) earn(ctx context.Context, now time.Time) error {
	if err := p.settle(ctx, now); err != nil {
		return err
	}
	st := p.r.d.Store
	open, err := st.ListTopics(ctx, p.scope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		return err
	}
	var unplaced []channels.UnplacedThread
	created := map[string]time.Time{}
	for _, t := range open {
		if t.Channel != "" {
			continue
		}
		unplaced = append(unplaced, channels.UnplacedThread{ID: t.ID, Kind: t.Kind, Area: ab.KindArea[t.Kind], At: t.CreatedAt})
		created[t.ID] = t.CreatedAt
	}
	if len(unplaced) < ab.ChannelEarnAfter {
		return nil
	}
	p.loaded = false
	if err := p.loadChannels(ctx); err != nil {
		return err
	}
	cols, err := st.ListTopics(ctx, p.scope, store.ListFilter{Class: ab.ClassCollection, IncludeArchived: true})
	if err != nil {
		return err
	}
	var last *time.Time
	for _, c := range cols {
		if c.Origin == ab.OriginAuto && (last == nil || c.CreatedAt.After(*last)) {
			at := c.CreatedAt
			last = &at
		}
	}
	props, err := st.Proposals(ctx, p.scope)
	if err != nil {
		return err
	}
	var proposed []string
	for _, pr := range props {
		proposed = append(proposed, pr.Name)
	}
	prop := channels.Earn(unplaced, p.chans, last, proposed, now)
	if prop == nil {
		return nil
	}
	if prop.Existing != "" {
		return p.move(ctx, prop.Existing, prop.ThreadIDs)
	}
	trust, err := st.TrustOf(ctx, p.scope, channels.ActionChannelCreate)
	if err != nil {
		return err
	}
	if trust.Level == automation.TrustTrusted {
		if err := p.makeChannel(ctx, prop.Name, prop.ThreadIDs); err != nil {
			return err
		}
		return st.AddProposal(ctx, store.ChannelProposal{Scope: p.scope, Name: prop.Name, ThreadIDs: prop.ThreadIDs,
			Status: store.ProposalAccepted, SettledAt: &now})
	}
	anchor := prop.ThreadIDs[0]
	for _, id := range prop.ThreadIDs {
		if created[id].After(created[anchor]) {
			anchor = id
		}
	}
	t, err := st.GetTopic(ctx, p.scope, anchor)
	if err != nil {
		return err
	}
	yes := "Start #" + prop.Name
	q := fmt.Sprintf("%d %s threads have no channel yet. Shall I start #%s for these?", len(prop.ThreadIDs), prop.Name, prop.Name)
	asked, err := p.askedChannels(ctx, props)
	if err != nil {
		return err
	}
	if !speakable(q, voice.ProseContext{Asked: asked}) {
		return nil // it would read as asking again; a name is proposed once
	}
	ask, err := st.OpenAsk(ctx, p.scope, t.Rev, store.Ask{TopicID: anchor, Kind: AskChannelCreate, Question: q,
		Options: []string{yes, declineOption}, Recommended: yes, ActionType: channels.ActionChannelCreate})
	if err != nil {
		return err
	}
	if err := st.AddProposal(ctx, store.ChannelProposal{Scope: p.scope, Name: prop.Name, AskID: ask.ID, AnchorID: anchor,
		ThreadIDs: prop.ThreadIDs}); err != nil {
		return err
	}
	if p.backfill {
		return nil // the backfill's closing rows include the anchor when it is recent
	}
	if _, err := p.r.d.Home.PostThreadRow(ctx, p.scope, anchor, q, wire.GroupNeedsYou, now); err != nil {
		return err
	}
	p.res.HomeItems++
	return nil
}

// askedChannels are the questions of every earlier channel proposal.
func (p *pass) askedChannels(ctx context.Context, props []store.ChannelProposal) ([]string, error) {
	var out []string
	for _, pr := range props {
		if pr.AskID == "" {
			continue
		}
		a, err := p.r.d.Store.GetAsk(ctx, p.scope, pr.AskID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, a.Question)
	}
	return out, nil
}

// settle acts on answered proposals: yes makes the channel and moves the
// threads; any other answer, or the Ask closing unanswered, declines it.
func (p *pass) settle(ctx context.Context, now time.Time) error {
	st := p.r.d.Store
	props, err := st.Proposals(ctx, p.scope)
	if err != nil {
		return err
	}
	for _, pr := range props {
		if pr.Status != store.ProposalPending || pr.AskID == "" {
			continue
		}
		ask, err := st.GetAsk(ctx, p.scope, pr.AskID)
		if err != nil {
			return err
		}
		status := ""
		switch {
		case ask.AnsweredAt != nil && accepts(ask):
			if err := p.makeChannel(ctx, pr.Name, pr.ThreadIDs); err != nil {
				return err
			}
			status = store.ProposalAccepted
		case ask.AnsweredAt != nil:
			status = store.ProposalDeclined
		case ask.ClosedAt != nil:
			status = store.ProposalClosed
		default:
			continue
		}
		if err := st.SettleProposal(ctx, p.scope, pr.Name, status); err != nil && !errors.Is(err, store.ErrStale) {
			return err
		}
	}
	return nil
}

// accepts reports a yes: the first option, or a plain "yes".
func accepts(a store.Ask) bool {
	ans := strings.TrimSpace(a.Answer)
	return (len(a.Options) > 0 && strings.EqualFold(ans, a.Options[0])) || strings.EqualFold(ans, "yes")
}

// makeChannel makes (or reuses) the auto channel and moves the threads in.
func (p *pass) makeChannel(ctx context.Context, name string, threadIDs []string) error {
	st := p.r.d.Store
	c, err := st.CreateTopic(ctx, ab.Topic{Scope: p.scope, Kind: ab.KindGeneric, Class: ab.ClassCollection,
		Key: "channel:" + name, Title: name, Origin: ab.OriginAuto})
	if errors.Is(err, store.ErrChannelNameTaken) {
		c, err = st.FindChannelByName(ctx, p.scope, name)
	}
	if err != nil {
		return err
	}
	return p.move(ctx, c.ID, threadIDs)
}

// move places threads in a channel by rule: one that already lives in a
// channel, or that you took out of this one, stays where it is.
func (p *pass) move(ctx context.Context, channelID string, threadIDs []string) error {
	for _, id := range threadIDs {
		err := p.r.d.Store.AddMember(ctx, p.scope, channelID, id, ab.MemberByKind)
		if errors.Is(err, store.ErrStale) {
			err = p.r.d.Store.AddMember(ctx, p.scope, channelID, id, ab.MemberByKind)
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	p.loaded = false
	return nil
}
