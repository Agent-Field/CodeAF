package topics

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/kinds" // built-in kinds
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// Service applies triaged updates to Topics and reads Today.
type Service struct {
	st *store.Store
}

// New makes the Topic service over a brain store.
func New(st *store.Store) *Service { return &Service{st: st} }

// Update is what triage proposes for one signal: which Topic (MatchID, else
// Key), the facts it brings, whether it needs the person, and the next step.
type Update struct {
	// Key is the stable dedupe key (booking ref, thread id, event id);
	// ThreadKey is used when Key is empty.
	Key       string
	ThreadKey string
	Title     string
	Kind      ab.Kind
	// MatchID is the open Topic triage proposes; it is used only when it
	// exists, is open and is in scope.
	MatchID string
	// Channel places the thread in a channel (id or name). Empty leaves the
	// placement as it is (a new thread lives only in the home chat). It never
	// moves a thread that already lives in another channel, nor puts back one
	// you removed: only you move threads (store.AddMember with reason you).
	Channel string
	Facts   []store.FactInput
	// NeedsYou marks the update as waiting on the person; Question opens an
	// Ask (once: the same open question is never asked again).
	NeedsYou    bool
	Question    string
	Options     []string
	Recommended string
	// ClosesOn are the Options that finish the case once chosen.
	ClosesOn   []string
	ActionType string
	Deadline   *time.Time
	Expires    *time.Time
	Importance ab.Importance
	Next       ab.Next
	SignalID   string
	Links      []ab.Link
	// Reopen lets a contradicting signal reopen a RESOLVED Topic with the same
	// key; otherwise a new Topic follows it.
	Reopen bool
	// Resolve is a proposal that this signal finishes the thread. Apply
	// resolves it only when nothing waits on you: no open Ask and a next
	// step that isn't yours. Otherwise it stays open and Applied says why.
	Resolve bool
	// At is when the signal happened; history backfill replays the last 30
	// days with it. Zero means the store clock.
	At time.Time
}

// Change is one slot whose current value changed: a delta ("return AC342 →
// UA902"); From is empty for a slot's first value.
type Change struct {
	Slot string `json:"slot"`
	From string `json:"from,omitempty"`
	To   string `json:"to"`
}

// Applied is what Apply did.
type Applied struct {
	Topic     ab.Topic   `json:"topic"`
	Created   bool       `json:"created"`
	Reopened  bool       `json:"reopened"`
	Changes   []Change   `json:"changes,omitempty"`
	AskOpened *store.Ask `json:"askOpened,omitempty"`
	// Resolved: the update's Resolve closed the thread. CloseRefused says
	// why a proposed close was refused ("" when none was).
	Resolved     bool   `json:"resolved,omitempty"`
	CloseRefused string `json:"closeRefused,omitempty"`
	// Joined: the update landed on a resolved case and left it resolved.
	Joined bool `json:"joined,omitempty"`
}

// Apply puts one update on the right Topic:
//
//  1. MatchID, if it exists, is open, is a thread and is in scope;
//  2. else the open Topic with the key;
//  3. else a resolved Topic with the key is reopened when Update.Reopen says
//     so, and otherwise joined (Applied.Joined: it stays resolved and nothing
//     else changes); else a new Topic is created, following the latest
//     terminal (expired or dismissed) one with that key.
//
// Then each fact is set (a new value supersedes the old one), the question
// opens an Ask unless the same one is already open, the next step, deadline,
// importance, sources and expiry are updated, and the state is derived:
// waiting_you, waiting_others, scheduled or active (store.DeriveState).
// Every write is revision-checked; a concurrent change fails with
// store.ErrStale and the caller retries the update.
func (s *Service) Apply(ctx context.Context, scope ab.Scope, u Update) (Applied, error) {
	if !scope.Valid() {
		return Applied{}, ab.ErrScopeWall
	}
	key := strings.TrimSpace(u.Key)
	if key == "" {
		key = strings.TrimSpace(u.ThreadKey)
	}
	if key == "" {
		return Applied{}, errors.New("afibrain: an update needs a key")
	}
	if u.Kind == "" {
		u.Kind = ab.KindGeneric
	}
	ctx = store.WithAt(ctx, u.At)
	now := u.At
	if now.IsZero() {
		now = s.st.Now()
	}
	channel, err := s.channel(ctx, scope, u.Channel)
	if err != nil {
		return Applied{}, err
	}
	var out Applied
	t, err := s.resolve(ctx, scope, key, u, &out)
	if err != nil {
		return Applied{}, err
	}
	if out.Joined {
		// The case is over: the signal is linked as one of its sources;
		// its facts, question and next step change nothing the person sees.
		if len(u.Links) > 0 {
			if t, err = s.st.UpdateTopic(ctx, scope, t.ID, t.Rev, func(x *ab.Topic) error {
				x.Sources = mergeLinks(x.Sources, u.Links)
				return nil
			}); err != nil {
				return Applied{}, err
			}
		}
		out.Topic = t
		return out, nil
	}
	slots := ab.Default.Kind(t.Kind)
	for _, f := range u.Facts {
		if !slots.HasSlot(f.Slot) {
			// Triaged as another kind than the thread it landed on: the
			// thread keeps its own kind's slots.
			continue
		}
		if f.Signal == "" {
			f.Signal = u.SignalID
		}
		ref := now
		if f.ValidFrom != nil {
			ref = *f.ValidFrom
		}
		f.Value = Absolute(f.Value, ref)
		if f.ValidTo == nil && kinds.TimeSlot(t.Kind, f.Slot) {
			// The engine dates a time slot itself: expiry follows from
			// the value, whether or not the model said when it ends.
			if at, ok := When(f.Value, ref); ok {
				f.ValidTo = &at
			}
		}
		res, err := s.st.SetFact(ctx, scope, t.ID, t.Rev, f)
		if err != nil {
			return Applied{}, err
		}
		t.Rev = res.Rev
		if res.Changed {
			c := Change{Slot: res.Fact.Slot, To: res.Fact.Value}
			if res.Superseded != nil {
				c.From = res.Superseded.Value
			}
			out.Changes = append(out.Changes, c)
		}
	}
	if t, err = s.settleAsks(ctx, scope, t, out.Changes, now); err != nil {
		return Applied{}, err
	}
	if q := strings.TrimSpace(u.Question); q != "" {
		ask, err := s.openAskOnce(ctx, scope, t, u, q)
		if err != nil {
			return Applied{}, err
		}
		out.AskOpened = ask
	}
	if t, err = s.st.GetTopic(ctx, scope, t.ID); err != nil {
		return Applied{}, err
	}
	spec := ab.Default.Kind(t.Kind)
	t, err = s.st.UpdateTopic(ctx, scope, t.ID, t.Rev, func(x *ab.Topic) error {
		if title := strings.TrimSpace(u.Title); title != "" && !out.Created {
			x.Title = title
		}
		if u.Next != (ab.Next{}) {
			x.Next = u.Next
		}
		if u.Deadline != nil {
			x.DeadlineAt = u.Deadline
		}
		if u.Expires != nil {
			x.ExpiresAt = u.Expires
		}
		if spec.Expiry != nil {
			if e := spec.Expiry(*x, now); e != nil {
				x.ExpiresAt = e
			}
		}
		if imp := u.Importance.Clamp(); imp > x.Importance {
			x.Importance = imp
		}
		x.Sources = mergeLinks(x.Sources, u.Links)
		// Needs you comes from typed evidence (AFI-ARCHITECTURE §1): an
		// open Ask, your step due within the lookahead (DeriveState), or
		// triage's needs_you backed by a deadline or a dated step of yours
		// within it (store.FlagBacked); Sweep brings a flagged step back
		// when the lookahead reaches it. The model's needs_you alone, with
		// none of these, never puts a thread there.
		flagged := u.NeedsYou && store.FlagBacked(x.Kind, x.DeadlineAt, x.Next, now)
		x.State = store.DeriveState(x.Kind, flagged || x.NeedsYou > 0, x.Next, now)
		if u.Resolve {
			// A resolving signal that moves the facts on settles the
			// questions asked before it: the situation ended without you.
			why := waitsOnYou(*x)
			if len(out.Changes) > 0 && out.AskOpened == nil && !store.YourStep(x.Kind, x.Next) {
				why = ""
			}
			if why != "" {
				out.CloseRefused = why
			} else {
				x.State, out.Resolved = ab.StateResolved, true
			}
		}
		return nil
	})
	if err != nil {
		return Applied{}, err
	}
	if channel != "" && t.Channel != channel {
		if err := s.st.AddMember(ctx, scope, channel, t.ID, ab.MemberByKind); err != nil {
			return Applied{}, err
		}
		if t, err = s.st.GetTopic(ctx, scope, t.ID); err != nil {
			return Applied{}, err
		}
	}
	out.Topic = t
	return out, nil
}

// settleAsks closes the thread's open questions whose recommended choice
// this update's new facts made true (store.ChoiceCameTrue): events answered
// them. It returns the thread at its new revision.
func (s *Service) settleAsks(ctx context.Context, scope ab.Scope, t ab.Topic, changes []Change, now time.Time) (ab.Topic, error) {
	if len(changes) == 0 {
		return t, nil
	}
	var values []string
	for _, c := range changes {
		values = append(values, c.To)
	}
	asks, err := s.st.AsksOf(ctx, scope, t.ID)
	if err != nil {
		return t, err
	}
	for _, a := range asks {
		if !a.Open() || store.HomeAsk(a.Kind) || !a.OpenedAt.Before(now) || !store.ChoiceCameTrue(a.Recommended, values) {
			continue
		}
		cur, err := s.st.GetTopic(ctx, scope, t.ID)
		if err != nil {
			return t, err
		}
		if t, err = s.st.SettleAsk(ctx, scope, cur.Rev, a.ID, "settled: "+a.Recommended); err != nil {
			return t, err
		}
	}
	return t, nil
}

// waitsOnYou says why a thread can't be resolved by a signal: an open Ask,
// or a next step of yours. "" when nothing waits on you.
func waitsOnYou(t ab.Topic) string {
	switch {
	case t.NeedsYou > 0:
		return "an open ask waits on you"
	case store.YourStep(t.Kind, t.Next):
		return "the next step is yours"
	}
	return ""
}

// channel resolves Update.Channel (an id, else a name) to a channel id.
func (s *Service) channel(ctx context.Context, scope ab.Scope, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if c, err := s.st.GetTopic(ctx, scope, ref); err == nil && c.Class == ab.ClassCollection {
		return c.ID, nil
	}
	c, err := s.st.FindChannelByName(ctx, scope, ref)
	if err != nil {
		return "", fmt.Errorf("afibrain: channel %q: %w", ref, err)
	}
	return c.ID, nil
}

// resolve finds or makes the Topic the update belongs to.
func (s *Service) resolve(ctx context.Context, scope ab.Scope, key string, u Update, out *Applied) (ab.Topic, error) {
	if id := strings.TrimSpace(u.MatchID); id != "" {
		t, err := s.st.GetTopic(ctx, scope, id)
		if err == nil && t.State.Open() && t.Class == ab.ClassCase {
			return t, nil
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return ab.Topic{}, err
		}
	}
	for attempt := 0; ; attempt++ {
		t, err := s.st.FindOpenByKey(ctx, scope, key)
		if err == nil {
			return t, nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return ab.Topic{}, err
		}
		follows := ""
		last, err := s.st.LatestByKey(ctx, scope, key)
		switch {
		case err == nil && last.State == ab.StateResolved && u.Reopen:
			t, err := s.st.ReopenTopic(ctx, scope, last.ID, last.Rev, ab.StateActive, u.SignalID)
			if err != nil {
				return ab.Topic{}, err
			}
			out.Reopened = true
			return t, nil
		case err == nil && last.State == ab.StateResolved && last.Class == ab.ClassCase && !(u.NeedsYou && u.Question != "" && len(u.Options) > 0):
			// Later news on a finished case joins it and leaves it
			// resolved: only a contradicting signal (Reopen) reopens it.
			// A new question with its answers is new work, so it opens a
			// follow-up below.
			out.Joined = true
			return last, nil
		case err == nil:
			follows = last.ID
		case !errors.Is(err, store.ErrNotFound):
			return ab.Topic{}, err
		}
		title := strings.TrimSpace(u.Title)
		if title == "" {
			title = ab.Default.Kind(u.Kind).Title
		}
		t, err = s.st.CreateTopic(ctx, ab.Topic{Scope: scope, Kind: u.Kind, Key: key, Title: title, Class: ab.ClassCase,
			Importance: u.Importance, Next: u.Next, DeadlineAt: u.Deadline, ExpiresAt: u.Expires,
			Sources: mergeLinks(nil, u.Links), Follows: follows})
		if errors.Is(err, store.ErrKeyOpen) && attempt == 0 {
			continue // another update opened it first; join that one
		}
		if err != nil {
			return ab.Topic{}, err
		}
		out.Created = true
		return t, nil
	}
}

// openAskOnce opens the question unless the same one is already open.
func (s *Service) openAskOnce(ctx context.Context, scope ab.Scope, t ab.Topic, u Update, q string) (*store.Ask, error) {
	asks, err := s.st.AsksOf(ctx, scope, t.ID)
	if err != nil {
		return nil, err
	}
	for _, a := range asks {
		if a.Open() && strings.EqualFold(a.Question, q) {
			return nil, nil
		}
	}
	deadline := u.Deadline
	if deadline == nil {
		deadline = t.DeadlineAt
	}
	a, err := s.st.OpenAsk(ctx, scope, t.Rev, store.Ask{TopicID: t.ID, Question: q, Options: u.Options,
		Recommended: u.Recommended, ClosesOn: u.ClosesOn, ActionType: u.ActionType, DeadlineAt: deadline})
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func mergeLinks(have, add []ab.Link) []ab.Link {
	out := append([]ab.Link(nil), have...)
	for _, l := range add {
		if strings.TrimSpace(l.Target) == "" {
			continue
		}
		dup := false
		for _, h := range out {
			if h.Target == l.Target {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, l)
		}
	}
	return out
}
