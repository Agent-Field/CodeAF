package run

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/channels"
	"github.com/Agent-Field/codeaf/internal/afibrain/home"
	"github.com/Agent-Field/codeaf/internal/afibrain/kinds"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/policy"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Action types the runner reads policy memory for.
const (
	// ActionThreadUpdate is a thread change reaching the person (home row, ping).
	ActionThreadUpdate = "thread_update"
	// ActionThreadMove is the person moving a thread to a channel. Its
	// policies' Match holds "kind", "channel" and "actor" or "domain"; they
	// are the learned moves placement follows.
	ActionThreadMove = channels.ActionThreadMove
)

// groupMoving is the home chat's "Moving" group (wire.HomeItem.Group:
// needs_you | moving | fyi); wire names only the needs-you one.
const groupMoving = "moving"

// Discusser is an optional HomeWriter extension: whether a thread was
// discussed in the home chat (quoted, or Afi answered about it).
type Discusser interface {
	Discussed(ctx context.Context, scope ab.Scope, threadID string) (bool, error)
}

// pass is one Step's or one Backfill's run over signals.
type pass struct {
	r        *Runner
	scope    ab.Scope
	now      time.Time
	budget   triage.Budget
	backfill bool
	// over stops triage for the rest of the pass: the budget refused, or
	// the model's price is unknown. Untriaged signals wait for a later step.
	over bool
	res  wire.StepResult
	// touched is every thread a signal landed on, with that signal's time.
	touched map[string]time.Time
	chans   []channels.ChannelInfo
	moves   []channels.LearnedMove
	loaded  bool
}

func (r *Runner) pass(scope ab.Scope, now time.Time, b triage.Budget, backfill bool) *pass {
	return &pass{r: r, scope: scope, now: now, budget: b, backfill: backfill, touched: map[string]time.Time{}}
}

// signal runs one untriaged signal through rules, triage, placement, apply
// and (outside a backfill) the home gate. now is the step's time; a
// backfill applies at the signal's own time instead.
func (p *pass) signal(ctx context.Context, sig ab.Signal, now time.Time) error {
	p.res.Signals++
	v, err := p.r.rules(ctx, p.scope, sig)
	if err != nil {
		return err
	}
	if v.Drop {
		p.res.Dropped++
		return p.r.mark(ctx, p.scope, sig.ID, markDropped, v.Reason)
	}
	return p.triage(ctx, sig, now)
}

// triage runs one kept signal through triage, placement, apply and (outside
// a backfill) the home gate.
func (p *pass) triage(ctx context.Context, sig ab.Signal, now time.Time) error {
	r := p.r
	if p.over {
		return nil // left untriaged: a later step retries it
	}
	cands, err := p.candidates(ctx, sig)
	if err != nil {
		return err
	}
	if r.d.Loc != nil {
		// The signal is read on the person's clock: the model's date line,
		// and the day and zone its slot values ("1:00 PM") are dated in.
		sig.OccurredAt = sig.OccurredAt.In(r.d.Loc)
	}
	d, u, err := triage.Triage(ctx, r.d.Completer, p.budget, sig, cands, nil)
	p.res.SpendUSD += u.CostUSD
	switch {
	case isOverBudget(err), errors.Is(err, triage.ErrUnpriced):
		// Unpriced is refused like over budget: no call, the signal stays
		// untriaged, and a later step retries it.
		p.over = true
		return nil
	case errors.Is(err, triage.ErrUnreadable):
		return r.mark(ctx, p.scope, sig.ID, markUnreadable, "true")
	case err != nil:
		return err
	}
	p.res.Triaged++
	at := now
	if p.backfill {
		at = sig.OccurredAt
	}
	if d.Noise || d.FYI {
		return r.d.Store.SetSignalTriage(ctx, p.scope, sig.ID, triageJSON(d), "")
	}
	if d.Topic.Match == "" {
		id, err := p.sameCase(ctx, d)
		if err != nil {
			return err
		}
		if id != "" {
			d.Topic.Match = id
			d.Notes = append(d.Notes, "matched by its identifying "+kinds.Identity(d.Kind))
		}
	}
	if d.Filed {
		// §14.8: a record is filed only when nothing shows a decision on
		// it is pending; kept open, it asks nothing new.
		why, err := memory.DecisionPending(ctx, r.d.Store, p.scope, d.Kind)
		if err != nil {
			return err
		}
		if why != "" {
			d.KeepOpen(why)
		}
	}
	target, err := p.target(ctx, d, sig)
	if err != nil {
		return err
	}
	var prev ab.TopicState
	if target != nil {
		prev = target.State
		// Never ask the person a question already put to them on this thread.
		if d.Question != "" {
			pc, err := proseContext(ctx, r.d.Store, p.scope, target.ID)
			if err != nil {
				return err
			}
			if !speakable(d.Question, pc) {
				if reasks(d.Question, pc) {
					// The Ask that put it to you carries its need: open,
					// it holds the thread on you; answered, it spent it.
					d.NeedsYou = false
				}
				d.DropQuestion()
			}
		}
	}
	place, err := p.place(ctx, d, sig)
	if err != nil {
		return err
	}
	up := update(d, sig, place.ChannelID, at)
	switch newer, err := r.d.Store.NewerVersion(ctx, p.scope, sig); {
	case err == nil:
		staleVersion(&up, newer)
		d.Notes = append(d.Notes, "older version "+sig.Version+" after "+newer.Version+": its facts go to history")
	case !errors.Is(err, store.ErrNotFound):
		return err
	}
	applied, err := r.d.Topics.Apply(ctx, p.scope, up)
	if errors.Is(err, store.ErrStale) {
		applied, err = r.d.Topics.Apply(ctx, p.scope, up)
	}
	if err != nil {
		return err
	}
	t := applied.Topic
	if applied.CloseRefused != "" {
		d.Notes = append(d.Notes, "close kept open: "+applied.CloseRefused)
	}
	if err := p.commitments(store.WithAt(ctx, at), d, sig, applied); err != nil {
		return err
	}
	quiet := false
	if applied.Created && learnable(d) {
		if quiet, err = memory.Quieted(ctx, r.d.Store, p.scope, t.Kind, sig.Actors, at); err != nil {
			return err
		}
	}
	if quiet {
		// You dismissed this kind from this sender enough to teach Afi: file
		// it silently, folded, with no post and no home row.
		if t, err = r.d.Store.UpdateTopic(store.WithAt(ctx, at), p.scope, t.ID, t.Rev, func(x *ab.Topic) error {
			x.State = ab.StateDismissed
			return nil
		}); err != nil {
			return err
		}
		d.Notes = append(d.Notes, "filed quietly: you dismissed this kind from this sender before")
		p.res.Created++
		return r.d.Store.SetSignalTriage(ctx, p.scope, sig.ID, triageJSON(d), t.ID)
	}
	if err := r.d.Store.SetSignalTriage(ctx, p.scope, sig.ID, triageJSON(d), t.ID); err != nil {
		return err
	}
	switch {
	case applied.Created:
		p.res.Created++
	case len(applied.Changes) > 0 || applied.AskOpened != nil || applied.Reopened:
		p.res.Updated++
	}
	if err := p.posts(store.WithAt(ctx, at), applied); err != nil {
		return err
	}
	if err := p.filed(store.WithAt(ctx, at), applied, sig); err != nil {
		return err
	}
	if at.After(p.touched[t.ID]) {
		p.touched[t.ID] = at
	}
	if p.backfill {
		return nil
	}
	return p.gate(withSignal(ctx, sig), applied, prev, d, now)
}

// sameCase is the open thread of the proposal's kind whose identifying slot
// (kinds.Identity: a booking reference) holds the value this signal brings,
// "" when none does: the same case, whatever key the model wrote for it.
func (p *pass) sameCase(ctx context.Context, d triage.Disposed) (string, error) {
	slot := kinds.Identity(d.Kind)
	if slot == "" {
		return "", nil
	}
	want := ""
	for _, f := range d.Facts {
		if f.Slot == slot {
			want = identityValue(f.Value)
		}
	}
	if want == "" {
		return "", nil
	}
	open, err := p.r.d.Store.ListTopics(ctx, p.scope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		return "", err
	}
	for _, t := range open {
		if f, ok := t.CurrentFact(slot); ok && t.Kind == d.Kind && identityValue(f.Value) == want {
			return t.ID, nil
		}
	}
	return "", nil
}

// identityValue compares references by their letters and digits alone.
func identityValue(v string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(v) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// update maps a disposed proposal onto a Topic update.
func update(d triage.Disposed, sig ab.Signal, channel string, at time.Time) topics.Update {
	u := topics.Update{Key: d.Topic.Key, ThreadKey: sig.ThreadKey, Title: d.Topic.Title, Kind: d.Kind,
		MatchID: d.Topic.Match, Channel: channel, NeedsYou: d.NeedsYou, Question: d.Question, Options: d.Options,
		Recommended: d.Recommended, ClosesOn: d.ClosesOn, Deadline: d.Deadline, Expires: d.Expires, Importance: d.Importance,
		SignalID: sig.ID, Links: sig.Links, Reopen: d.Reopen, Next: d.Next, Resolve: d.Close == triage.CloseResolved, At: at}
	from := sig.OccurredAt
	for _, f := range d.Facts {
		v := from
		u.Facts = append(u.Facts, store.FactInput{Slot: f.Slot, Value: f.Value, ValidFrom: &v, ValidTo: f.ValidTo,
			Confidence: f.Confidence, Signal: sig.ID, Origin: ab.OriginInferred})
	}
	return u
}

// learnable reports whether a new thread may be filed quietly by a learned
// dismissal: never one that needs you, asks, or matters.
func learnable(d triage.Disposed) bool {
	return !d.NeedsYou && d.Question == "" && d.Importance < ab.ImportanceHigh && d.Deadline == nil
}

// commitments keeps the ledger: a promise triage read is recorded on its
// thread, and a thread the signal resolved closes its open promises.
func (p *pass) commitments(ctx context.Context, d triage.Disposed, sig ab.Signal, a topics.Applied) error {
	st := p.r.d.Store
	if c := d.Commitment; c != nil {
		if _, err := st.AddCommitment(ctx, p.scope, store.CommitmentInput{By: c.By, To: c.To, What: c.What, DueAt: c.Due,
			Signal: sig.ID, TopicID: a.Topic.ID}); err != nil {
			return err
		}
	}
	if !a.Resolved {
		return nil
	}
	open, err := st.OpenCommitments(ctx, p.scope, store.CommitmentFilter{})
	if err != nil {
		return err
	}
	for _, c := range open {
		if c.TopicID != a.Topic.ID {
			continue
		}
		if _, err := st.UpdateCommitment(ctx, p.scope, c.ID, c.Rev, store.CommitmentPatch{Status: store.CommitmentDone}); err != nil {
			return err
		}
	}
	return nil
}

// staleVersion dates an out-of-order version's facts before the newer
// version Afi already holds, so they land in history and never supersede it
// (bi-temporal: what was true earlier never replaces what is true now).
func staleVersion(u *topics.Update, newer ab.Signal) {
	before := newer.OccurredAt.Add(-time.Millisecond)
	for i := range u.Facts {
		if vf := u.Facts[i].ValidFrom; vf == nil || vf.After(before) {
			b := before
			u.Facts[i].ValidFrom = &b
		}
	}
}

// posts writes the thread's stream: one "new" post when it opened, else one
// delta per changed slot. That is what makes a thread and its channel unread.
func (p *pass) posts(ctx context.Context, a topics.Applied) error {
	st := p.r.d.Store
	pc, err := proseContext(ctx, st, p.scope, a.Topic.ID)
	if err != nil {
		return err
	}
	post := func(kind string, it ab.Item) error {
		it, ok := postItem(it, a.Topic, pc)
		if !ok {
			return nil // nothing sayable; the thread's facts still changed
		}
		_, err := st.AppendPost(ctx, p.scope, ab.Post{TopicID: a.Topic.ID, Author: ab.AuthorAfi, Kind: kind, Item: it})
		return err
	}
	if a.Created {
		return post(ab.PostNew, voice.NewItem(a.Topic))
	}
	for _, c := range a.Changes {
		if err := post(ab.PostDelta, voice.DeltaItem(a.Topic, c.Slot, c.From, c.To)); err != nil {
			return err
		}
	}
	return nil
}

// filed writes the Result of an expense a receipt resolved (Afi filed it):
// the thread folds with its receipt chip in Handled.
func (p *pass) filed(ctx context.Context, a topics.Applied, sig ab.Signal) error {
	if !a.Resolved || a.Topic.Kind != ab.KindExpense || !triage.IsReceipt(sig) {
		return nil
	}
	line := "Filed the receipt."
	if title := strings.TrimSpace(a.Topic.Title); strings.Contains(strings.ToLower(title), "receipt") {
		line = "Filed the " + title + "."
	}
	_, err := p.r.d.Store.AppendPost(ctx, p.scope, ab.Post{TopicID: a.Topic.ID, Author: ab.AuthorAfi, Kind: ab.PostResult,
		Item: ab.Item{TopicID: a.Topic.ID, Kind: ab.ItemResult, Head: []ab.Segment{ab.T(line)}}})
	return err
}

// target is the open thread the proposal will land on (as topics.Apply
// resolves it: the proven match, else the open thread with the key), or nil
// for a new one.
func (p *pass) target(ctx context.Context, d triage.Disposed, sig ab.Signal) (*ab.Topic, error) {
	st := p.r.d.Store
	if d.Topic.Match != "" {
		t, err := st.GetTopic(ctx, p.scope, d.Topic.Match)
		if err == nil && t.State.Open() && t.Class == ab.ClassCase {
			return &t, nil
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	key := strings.TrimSpace(d.Topic.Key)
	if key == "" {
		key = sig.ThreadKey
	}
	t, err := st.FindOpenByKey(ctx, p.scope, key)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// candidates offers the open threads most likely to be this signal's: the
// same mail or event thread first, then title overlap with the subject, then
// the most recently updated.
func (p *pass) candidates(ctx context.Context, sig ab.Signal) ([]triage.Candidate, error) {
	open, err := p.r.d.Store.ListTopics(ctx, p.scope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		return nil, err
	}
	type scored struct {
		c     triage.Candidate
		score float64
		order int
	}
	var all []scored
	for i, t := range open {
		keys, _, err := p.r.d.Store.ThreadSignals(ctx, p.scope, t.ID)
		if err != nil {
			return nil, err
		}
		c := triage.Candidate{ID: t.ID, Key: t.Key, Title: t.Title, Kind: t.Kind, Facts: map[string]string{}, ThreadKeys: keys}
		for _, f := range t.Facts {
			if f.Current() {
				c.Facts[f.Slot] = f.Value
			}
		}
		s := triage.Overlap(t.Title, sig.Subject)
		for _, k := range keys {
			if k == sig.ThreadKey && k != "" {
				s += 2
			}
		}
		all = append(all, scored{c, s, i})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		return all[i].order < all[j].order
	})
	var out []triage.Candidate
	for _, s := range all {
		if len(out) == triage.MaxCandidates {
			break
		}
		out = append(out, s.c)
	}
	return out, nil
}

// place picks the thread's channel with channels.Place; below the threshold
// it is "" and the thread lives only in the home chat.
func (p *pass) place(ctx context.Context, d triage.Disposed, sig ab.Signal) (channels.Placement, error) {
	if err := p.loadChannels(ctx); err != nil {
		return channels.Placement{}, err
	}
	info := channels.ThreadInfo{Kind: d.Kind, Title: d.Topic.Title, Actors: actorAddresses(sig.Actors), Area: area(d.Topic.Channel, d.Kind)}
	return channels.Place(info, p.chans, p.moves, ""), nil
}

// area is a thread's area: triage's proposed starter name, else its kind's
// default area ("" for a generic thread triage gave none).
func area(proposed string, kind ab.Kind) string {
	if a := ab.ChannelName(proposed); ab.IsStarter(a) {
		return a
	}
	return ab.KindArea[kind]
}

// threadArea is the area triage last proposed for a thread's signals, else
// its kind's default area.
func (p *pass) threadArea(ctx context.Context, t ab.Topic) (string, error) {
	raws, err := p.r.d.Store.ThreadTriages(ctx, p.scope, t.ID)
	if err != nil {
		return "", err
	}
	for i := len(raws) - 1; i >= 0; i-- {
		var d triage.Disposed
		if json.Unmarshal(raws[i], &d) == nil && d.Topic.Channel != "" {
			return area(d.Topic.Channel, t.Kind), nil
		}
	}
	return ab.KindArea[t.Kind], nil
}

// loadChannels reads the channels with their recent kinds and actors, and
// the learned moves, once per pass (earning a channel reloads them).
func (p *pass) loadChannels(ctx context.Context) error {
	if p.loaded {
		return nil
	}
	st := p.r.d.Store
	cols, err := st.ListTopics(ctx, p.scope, store.ListFilter{Class: ab.ClassCollection})
	if err != nil {
		return err
	}
	named, err := channels.RenamedByYou(ctx, st, p.scope)
	if err != nil {
		return err
	}
	since := p.now.Add(-ab.ChannelEarnWindow)
	p.chans = p.chans[:0]
	for _, c := range cols {
		info := channels.ChannelInfo{ID: c.ID, Name: c.Title, Origin: c.Origin, Muted: c.Muted, RecentKinds: map[ab.Kind]int{},
			NamedByYou: named[c.ID]}
		if c.Origin == ab.OriginAuto {
			// An earned channel's key keeps the area it was earned for.
			info.Area = strings.TrimPrefix(c.Key, channelKeyPrefix)
		}
		if c.Rule != nil {
			info.AgentJob = c.Rule.Agent
		}
		members, err := st.ListTopics(ctx, p.scope, store.ListFilter{Class: ab.ClassCase, CollectionID: c.ID, IncludeArchived: true})
		if err != nil {
			return err
		}
		for _, m := range members {
			if m.UpdatedAt.Before(since) {
				continue
			}
			info.RecentKinds[m.Kind]++
			_, actors, err := st.ThreadSignals(ctx, p.scope, m.ID)
			if err != nil {
				return err
			}
			info.RecentActors = append(info.RecentActors, actorAddresses(actors)...)
		}
		p.chans = append(p.chans, info)
	}
	if p.moves, err = channels.LearnedMoves(ctx, st, p.scope); err != nil {
		return err
	}
	p.loaded = true
	return nil
}

// actorAddresses reduces "Name <a@b>" to "a@b" so actors compare by address.
func actorAddresses(actors []string) []string {
	out := make([]string, 0, len(actors))
	for _, a := range actors {
		if a = channels.ActorAddress(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// gate decides whether a change enters the home chat and whether it pings.
func (p *pass) gate(ctx context.Context, a topics.Applied, prev ab.TopicState, d triage.Disposed, now time.Time) error {
	r, t := p.r, a.Topic
	change := home.Change{
		NeedsYouNow:  a.AskOpened != nil || (t.State == ab.StateWaitingYou && prev != ab.StateWaitingYou),
		TimeCritical: timeCritical(t, now, r.d.Loc),
	}
	if !a.Created && !a.Reopened && len(a.Changes) == 0 && !change.NeedsYouNow {
		return nil // nothing the person could see changed
	}
	discussed := false
	if dh, ok := r.d.Home.(Discusser); ok {
		var err error
		if discussed, err = dh.Discussed(ctx, p.scope, t.ID); err != nil {
			return err
		}
	}
	day := r.day(now)
	pings, err := r.d.Store.PingsOn(ctx, p.scope, day)
	if err != nil {
		return err
	}
	rules, err := p.rules(ctx)
	if err != nil {
		return err
	}
	impact := policy.ImpactMinor
	if change.NeedsYouNow || t.Importance >= ab.ImportanceHigh {
		impact = policy.ImpactMatters
	}
	inFocus := r.d.InFocus != nil && r.d.InFocus(now)
	v := policy.Decide(policy.Proposal{TopicID: t.ID, ActionType: ActionThreadUpdate, Certainty: d.Confidence, Impact: impact,
		Reversibility: ab.ReversibleEasy, TimeCritical: change.TimeCritical, DeadlineAt: actBy(t, now), Importance: t.Importance},
		policy.Context{Now: now, PingsToday: pings, QuietHours: r.d.QuietHours, Location: r.d.Loc, InFocusOrMeeting: inFocus,
			Muted: t.Muted, Policies: rules, NaturalMoments: r.d.Moments})
	if !home.Enters(change, t, discussed, v.Outcome) {
		return nil
	}
	sigID := ""
	if sig, ok := PingSignal(ctx); ok {
		sigID = sig.ID
	}
	lead, err := p.leadIn(ctx, t, change, sigID)
	if err != nil {
		return err
	}
	group := wire.GroupNeedsYou
	if !change.NeedsYouNow && t.State != ab.StateWaitingYou {
		group = groupMoving
	}
	if _, err := r.d.Home.PostThreadRow(ctx, p.scope, t.ID, lead, group, now); err != nil {
		return err
	}
	p.res.HomeItems++
	if (v.Outcome != ab.OutcomePing && v.Outcome != ab.OutcomePingAsk) || v.Deliver != policy.DeliverNow {
		return nil
	}
	// Only a moment that needs the person interrupts them: a later update on
	// a thread that is still time-critical reaches the home chat, not a ping.
	if !change.NeedsYouNow {
		return nil
	}
	ok, err := r.d.Store.TakePing(ctx, p.scope, day, policy.MaxPingsPerDay)
	if err != nil || !ok {
		return err
	}
	p.res.Pings++
	if r.d.Ping != nil {
		return r.d.Ping(ctx, p.scope, t.ID, lead)
	}
	return nil
}

// rules are the person's procedural policies for thread updates.
func (p *pass) rules(ctx context.Context) ([]policy.Rule, error) {
	pols, err := p.r.d.Store.PoliciesFor(ctx, p.scope, ActionThreadUpdate)
	if err != nil {
		return nil, err
	}
	out := make([]policy.Rule, 0, len(pols))
	for _, pol := range pols {
		out = append(out, policy.Rule{ActionType: pol.ActionType, Effect: pol.Effect})
	}
	return out, nil
}

// actBy is when acting on the thread stops helping: its deadline, else the
// earliest time still ahead among its dated time slots (a departure, a
// start), whether or not the model named a deadline.
func actBy(t ab.Topic, now time.Time) *time.Time {
	if t.DeadlineAt != nil {
		return t.DeadlineAt
	}
	var by *time.Time
	for _, f := range t.Facts {
		if f.Current() && f.ValidTo != nil && f.ValidTo.After(now) && kinds.TimeSlot(t.Kind, f.Slot) && (by == nil || f.ValidTo.Before(*by)) {
			v := *f.ValidTo
			by = &v
		}
	}
	return by
}

// timeCritical: the deadline is within the ping window, or it is a same-day
// travel disruption (a critical travel thread that needs you, due today).
func timeCritical(t ab.Topic, now time.Time, loc *time.Location) bool {
	by := actBy(t, now)
	if by == nil || !by.After(now) {
		return false
	}
	if by.Sub(now) <= policy.PingWindow {
		return true
	}
	y1, m1, d1 := by.In(loc).Date()
	y2, m2, d2 := now.In(loc).Date()
	sameDay := y1 == y2 && m1 == m2 && d1 == d2
	return sameDay && t.Kind == ab.KindTravel && t.Importance >= ab.ImportanceCritical && topics.NeedsYou(t)
}
