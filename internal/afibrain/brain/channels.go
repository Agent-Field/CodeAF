package brain

import (
	"context"
	"sort"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/channels"
	"github.com/Agent-Field/codeaf/internal/afibrain/home"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// EmptyChannelsLine is the one line the channel list shows when Afi has
// earned no channel yet. It says what a channel is: an empty list that only
// said channels would come never said what they were for (owner review,
// round 3). The desk words its fallback the same (shell/RailAfiChannels.tsx).
const EmptyChannelsLine = "A channel gathers what Afi follows for you on one subject, like a trip or an agent’s work. Afi opens one when a subject keeps coming up."

// channel reads a collection Topic in scope; a thread reads as ErrNotFound.
func (b *Brain) channel(ctx context.Context, scope ab.Scope, id string) (ab.Topic, error) {
	if err := checkScope(scope); err != nil {
		return ab.Topic{}, err
	}
	c, err := b.st.GetTopic(ctx, scope, id)
	if err != nil {
		return ab.Topic{}, err
	}
	if c.Class != ab.ClassCollection {
		return ab.Topic{}, store.ErrNotFound
	}
	return c, nil
}

// channelRow builds a channel's row from its threads: unread when the
// channel or any thread has an unseen post, needsYou counts threads in the
// needs-you desk group, threads counts the open ones.
func channelRow(c ab.Topic, threads []ab.Topic, now time.Time) wire.ChannelRow {
	origin := c.Origin
	if origin == "" {
		origin = ab.OriginAuto
	}
	r := wire.ChannelRow{ID: c.ID, Rev: c.Rev, Name: c.Title, Origin: origin, Unread: c.Unread(), Muted: c.Muted, LastPostAt: c.LastPostAt}
	for _, t := range threads {
		if t.State.Open() {
			r.Threads++
		}
		if t.Unread() {
			r.Unread = true
		}
		if home.DeskGroup(t, Working(t)) == home.GroupNeedsYou {
			r.NeedsYou++
		}
		if t.LastPostAt != nil && (r.LastPostAt == nil || t.LastPostAt.After(*r.LastPostAt)) {
			at := *t.LastPostAt
			r.LastPostAt = &at
		}
	}
	_, quiet := channels.QuietFold([]channels.ChannelRowInput{{ID: c.ID, LastPostAt: r.LastPostAt, CreatedAt: c.CreatedAt, NeedsYou: r.NeedsYou}}, now)
	r.Quiet = len(quiet) == 1
	return r
}

// threadsByChannel groups the scope's live threads by channel id.
func (b *Brain) threadsByChannel(ctx context.Context, scope ab.Scope) (map[string][]ab.Topic, error) {
	ts, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase})
	if err != nil {
		return nil, err
	}
	out := map[string][]ab.Topic{}
	for _, t := range ts {
		if t.Channel != "" {
			out[t.Channel] = append(out[t.Channel], t)
		}
	}
	return out, nil
}

// Channels is afi.channels.list: every live channel, muted and quiet ones
// included (quiet ones flagged and sorted last, to fold), with the quiet and
// archived counts.
func (b *Brain) Channels(ctx context.Context, scope ab.Scope, p wire.ChannelsListParams) (wire.ChannelsList, error) {
	if err := checkScope(scope); err != nil {
		return wire.ChannelsList{}, err
	}
	all, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCollection, IncludeArchived: true})
	if err != nil {
		return wire.ChannelsList{}, err
	}
	byChan, err := b.threadsByChannel(ctx, scope)
	if err != nil {
		return wire.ChannelsList{}, err
	}
	now := b.now()
	out := wire.ChannelsList{Channels: []wire.ChannelRow{}}
	live := 0
	for _, c := range all {
		if c.ArchivedAt != nil {
			out.Archived++
			continue
		}
		live++
		r := channelRow(c, byChan[c.ID], now)
		if r.Quiet {
			out.Quiet++
		}
		if p.UnreadOnly && !r.Unread {
			continue
		}
		out.Channels = append(out.Channels, r)
	}
	sort.SliceStable(out.Channels, func(i, j int) bool {
		a, c := out.Channels[i], out.Channels[j]
		if a.Quiet != c.Quiet {
			return !a.Quiet
		}
		return a.Name < c.Name
	})
	if live == 0 {
		out.EmptyLine = EmptyChannelsLine
	}
	return out, nil
}

// Channel is afi.channel.get: the row, its threads (open in desk order, then
// done, which the desk folds) and an agent channel's header.
func (b *Brain) Channel(ctx context.Context, scope ab.Scope, id string) (wire.ChannelView, error) {
	c, err := b.channel(ctx, scope, id)
	if err != nil {
		return wire.ChannelView{}, err
	}
	ts, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, CollectionID: c.ID})
	if err != nil {
		return wire.ChannelView{}, err
	}
	k, err := b.kit(ctx, scope)
	if err != nil {
		return wire.ChannelView{}, err
	}
	v := wire.ChannelView{Channel: channelRow(c, ts, k.now), Threads: k.rows(ts)}
	for _, r := range v.Threads {
		if r.DeskGroup == wire.GroupDone {
			v.Folded++
		}
	}
	if agents := b.agentJobs(); c.Origin == ab.OriginAgent && agents != nil {
		if v.Agent, err = agents.Header(ctx, scope, c.ID); err != nil {
			return wire.ChannelView{}, err
		}
	}
	return v, nil
}

// channelRowByID reads one channel's row.
func (b *Brain) channelRowByID(ctx context.Context, scope ab.Scope, id string) (wire.ChannelRow, error) {
	c, err := b.channel(ctx, scope, id)
	if err != nil {
		return wire.ChannelRow{}, err
	}
	ts, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, CollectionID: c.ID})
	if err != nil {
		return wire.ChannelRow{}, err
	}
	return channelRow(c, ts, b.now()), nil
}
