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

// AskChannelCreate is the Ask kind of a channel proposal, a home-chat
// question (store.HomeAsk).
const AskChannelCreate = store.AskChannelCreate

// channelKeyPrefix keys an earned channel by the area it was earned for.
const channelKeyPrefix = "channel:"

// declineOption is the proposal's "no" option.
const declineOption = "Not now"

// earn settles answered channel proposals, then runs channels.Earn over the
// unplaced threads (open threads with no channel, from the last 30 days).
//
// A proposal is asked once, as a channel_create Ask anchored on the most
// recent of its threads (anchorOf): there is no home Topic, and a system
// "afi" Topic would show up as a phantom thread in every list, while the
// newest thread is one the person recognizes and is moved by the answer. Every proposed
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
	// Threads Afi resolved (a filed receipt) are history in their area too:
	// they count toward earning and move into the channel, but only an open
	// thread can carry the question.
	done, err := st.ListTopics(ctx, p.scope, store.ListFilter{Class: ab.ClassCase, States: []ab.TopicState{ab.StateResolved}})
	if err != nil {
		return err
	}
	var unplaced []channels.UnplacedThread
	byID := map[string]ab.Topic{}
	for _, t := range append(open, done...) {
		if t.Channel != "" {
			continue
		}
		if t.State.Open() && t.ExpiresAt != nil && !t.ExpiresAt.After(now) {
			continue // expired already, though the sweep at the end of the step moves it
		}
		a, err := p.threadArea(ctx, t)
		if err != nil {
			return err
		}
		unplaced = append(unplaced, channels.UnplacedThread{ID: t.ID, Kind: t.Kind, Area: a, At: t.CreatedAt})
		byID[t.ID] = t
	}
	if len(unplaced) == 0 {
		return nil // an area's channel takes even one late thread (Earn)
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
	// A proposal is how Afi opens a channel: the one new channel a week is
	// counted from when it was asked, whatever the answer (or none yet) and
	// however late the yes came. Channels from before proposals were
	// recorded count from when they were made.
	var askedAt *time.Time
	for _, pr := range props {
		if at := pr.ProposedAt; !at.IsZero() && (askedAt == nil || at.After(*askedAt)) {
			askedAt = &at
		}
	}
	if askedAt != nil {
		last = askedAt
	}
	// Every name asked about and not accepted competes no more: a "no" (or a
	// question still open) is never asked again. An accepted name is a
	// channel, so Earn moves its area's threads there (Existing).
	var declined []string
	for _, pr := range props {
		if pr.Status != store.ProposalAccepted {
			declined = append(declined, pr.Name)
		}
	}
	prop := channels.Earn(unplaced, p.chans, last, declined, now)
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
		err := st.AddProposal(ctx, store.ChannelProposal{Scope: p.scope, Name: prop.Name, ThreadIDs: prop.ThreadIDs,
			Status: store.ProposalAccepted, SettledAt: &now})
		if errors.Is(err, store.ErrProposed) {
			return nil // made once already (and since renamed or removed): not again
		}
		if err != nil {
			return err
		}
		return p.makeChannel(ctx, prop.Name, prop.ThreadIDs)
	}
	t := anchorOf(prop.ThreadIDs, byID)
	if !t.State.Open() {
		return nil // asked once an open thread of the area arrives
	}
	anchor := t.ID
	yes := "Start #" + prop.Name
	q := fmt.Sprintf("%d %s threads have no channel yet. Shall I start #%s for these?", len(prop.ThreadIDs), prop.Name, prop.Name)
	asked, err := p.askedChannels(ctx, props)
	if err != nil {
		return err
	}
	if !speakable(q, voice.ProseContext{Asked: asked}) {
		return nil // it would read as asking again; a name is proposed once
	}
	// The name is recorded before the question is asked: if anything fails
	// in between, the name stays proposed and is never asked twice.
	err = st.AddProposal(ctx, store.ChannelProposal{Scope: p.scope, Name: prop.Name, ThreadIDs: prop.ThreadIDs})
	if errors.Is(err, store.ErrProposed) {
		return nil
	}
	if err != nil {
		return err
	}
	ask, err := st.OpenAsk(ctx, p.scope, t.Rev, store.Ask{TopicID: anchor, Kind: AskChannelCreate, Question: q,
		Options: []string{yes, declineOption}, Recommended: yes, ActionType: channels.ActionChannelCreate})
	if err != nil {
		return err
	}
	if err := st.SetProposalAsk(ctx, p.scope, prop.Name, ask.ID, anchor); err != nil {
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
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		status := ""
		switch {
		case err != nil: // the Ask went with its thread
			status = store.ProposalClosed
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

// anchorOf picks the open thread a proposal's question lives on: the most
// recent one Afi is not waiting on someone else for (asking flips its state
// to waiting on you until answered), else the most recent open one. With no
// open thread it is the zero Topic.
func anchorOf(ids []string, byID map[string]ab.Topic) ab.Topic {
	var best, any ab.Topic
	for _, id := range ids {
		t := byID[id]
		if !t.State.Open() {
			continue
		}
		if any.ID == "" || t.CreatedAt.After(any.CreatedAt) {
			any = t
		}
		free := t.State != ab.StateWaitingOthers && t.State != ab.StateScheduled
		if free && (best.ID == "" || t.CreatedAt.After(best.CreatedAt)) {
			best = t
		}
	}
	if best.ID != "" {
		return best
	}
	return any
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
		Key: channelKeyPrefix + name, Title: name, Origin: ab.OriginAuto})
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
