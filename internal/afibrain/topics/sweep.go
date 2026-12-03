package topics

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// FoldedWindow is how far back "Folded today" counts closed threads.
const FoldedWindow = 24 * time.Hour

// SweepResult lists what one sweep changed, by Topic or Ask id.
type SweepResult struct {
	Expired  []string `json:"expired,omitempty"`
	Archived []string `json:"archived,omitempty"`
	// Aged are Asks that newly moved into "Still open".
	Aged []string `json:"aged,omitempty"`
	// Due are open threads whose step of yours, or flagged deadline or
	// dated step, came due (waiting_you).
	Due []string `json:"due,omitempty"`
	// Lapsed are threads waiting on you that nothing typed holds there any
	// more (a flag whose deadline has passed); they stay open.
	Lapsed []string `json:"lapsed,omitempty"`
}

// Sweep runs the clock rules as of now, silently: open threads past their
// expiry become expired (their Asks close with them); a step of yours, or a
// flagged thread's deadline, that comes due moves its thread to waiting_you,
// and one that nothing typed holds there any more leaves it (a flag whose
// deadline has passed); terminal threads past afibrain.ArchiveAt are
// archived; unanswered Asks older than StillOpenAfter move into "Still
// open" once. No message is sent.
func (s *Service) Sweep(ctx context.Context, scope ab.Scope, now time.Time) (SweepResult, error) {
	var out SweepResult
	if !scope.Valid() {
		return out, ab.ErrScopeWall
	}
	ctx = store.WithAt(ctx, now)
	open, err := s.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		return out, err
	}
	for _, t := range open {
		if t.ExpiresAt == nil || t.ExpiresAt.After(now) {
			continue
		}
		got, err := s.st.UpdateTopic(ctx, scope, t.ID, t.Rev, func(x *ab.Topic) error {
			x.State = ab.StateExpired
			return nil
		})
		if err != nil {
			return out, err
		}
		out.Expired = append(out.Expired, t.ID)
		if got.ArchivedAt != nil {
			out.Archived = append(out.Archived, t.ID)
		}
	}
	// A step of yours, or a flagged thread's deadline or dated step, needs
	// you once its moment comes (the Lookahead reaches it), whichever open
	// state the thread waited in.
	for _, t := range open {
		if t.ExpiresAt != nil && !t.ExpiresAt.After(now) {
			continue
		}
		if t.State == ab.StateWaitingYou {
			// Nothing typed holds it on you any more: no open Ask, no
			// step of yours due, and no deadline ahead or dated step
			// backing its flag (store.FlagBacked; a passed deadline backs
			// nothing). The thread stays open until it expires.
			to := store.DeriveState(t.Kind, t.NeedsYou > 0, t.Next, now)
			if to == ab.StateWaitingYou || store.FlagBacked(t.Kind, t.DeadlineAt, t.Next, now) {
				continue
			}
			if _, err := s.st.UpdateTopic(ctx, scope, t.ID, t.Rev, func(x *ab.Topic) error {
				x.State = to
				return nil
			}); err != nil {
				return out, err
			}
			out.Lapsed = append(out.Lapsed, t.ID)
			continue
		}
		if store.DeriveState(t.Kind, t.NeedsYou > 0, t.Next, now) != ab.StateWaitingYou {
			flagged, err := s.flagged(ctx, scope, t, now)
			if err != nil {
				return out, err
			}
			if !flagged {
				continue
			}
		}
		if _, err := s.st.UpdateTopic(ctx, scope, t.ID, t.Rev, func(x *ab.Topic) error {
			x.State = ab.StateWaitingYou
			return nil
		}); err != nil {
			return out, err
		}
		out.Due = append(out.Due, t.ID)
	}
	closed, err := s.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, States: store.TerminalStates})
	if err != nil {
		return out, err
	}
	for _, t := range closed {
		at := ab.ArchiveAt(t)
		if t.ArchivedAt != nil || at == nil || at.After(now) {
			continue
		}
		// An empty edit is enough: UpdateTopic applies the archive rule as of
		// now, and the revision moves because the thread leaves the sidebar.
		got, err := s.st.UpdateTopic(ctx, scope, t.ID, t.Rev, func(*ab.Topic) error { return nil })
		if err != nil {
			return out, err
		}
		if got.ArchivedAt != nil {
			out.Archived = append(out.Archived, t.ID)
		}
	}
	asks, err := s.st.OpenAsks(ctx, scope)
	if err != nil {
		return out, err
	}
	for _, a := range asks {
		if !StillOpen(a, now) {
			continue
		}
		fresh, err := s.st.MarkAged(ctx, scope, a.ID)
		if err != nil {
			return out, err
		}
		if fresh {
			out.Aged = append(out.Aged, a.ID)
		}
	}
	return out, nil
}

// flagged reports a thread whose latest triage said it needs you, now that
// its deadline or dated step of yours is within the lookahead
// (store.FlagBacked): the flag waited for that evidence, and comes due now.
// An Ask carries the flags raised while it was open: one still open holds
// the thread in waiting on you, and one answered or closed since spent
// them. A flag raised after every Ask on the thread had closed is new need.
func (s *Service) flagged(ctx context.Context, scope ab.Scope, t ab.Topic, now time.Time) (bool, error) {
	if !store.FlagBacked(t.Kind, t.DeadlineAt, t.Next, now) {
		return false, nil
	}
	raw, received, ok, err := s.st.LatestThreadTriage(ctx, scope, t.ID)
	if err != nil || !ok {
		return false, err
	}
	asks, err := s.st.AsksOf(ctx, scope, t.ID)
	if err != nil {
		return false, err
	}
	for _, a := range asks {
		if !store.HomeAsk(a.Kind) && (a.ClosedAt == nil || !a.ClosedAt.Before(received)) {
			return false, nil
		}
	}
	var last struct{ NeedsYou bool }
	if json.Unmarshal(raw, &last) != nil {
		return false, nil
	}
	return last.NeedsYou, nil
}

// AskRow is one folded "Still open" row.
type AskRow struct {
	Ask        store.Ask `json:"ask"`
	TopicTitle string    `json:"topicTitle"`
}

// TodayView is Today's sections. Channels (collections) are never listed.
type TodayView struct {
	// NeedsYou: threads waiting on the person with an Ask not yet aged (or a
	// next step that is theirs), best first.
	NeedsYou []ab.Topic `json:"needsYou"`
	// Moving: open threads with an unread post from the last MovingWindow
	// (what moved today). Older news folds into the "for your info" count,
	// whatever the thread waits on, so a quiet day stays quiet.
	Moving []ab.Topic `json:"moving"`
	// StillOpen: unanswered Asks older than StillOpenAfter, folded.
	StillOpen []AskRow `json:"stillOpen"`
	// FoldedToday counts threads closed in the last day (not pinned).
	FoldedToday int `json:"foldedToday"`
	// Quiet counts the other open threads with nothing new for QuietAfter.
	Quiet int `json:"quiet"`
}

// Today builds the Today view as of now.
func (s *Service) Today(ctx context.Context, scope ab.Scope, now time.Time) (TodayView, error) {
	var v TodayView
	if !scope.Valid() {
		return v, ab.ErrScopeWall
	}
	open, err := s.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		return v, err
	}
	asks, err := s.st.OpenAsks(ctx, scope)
	if err != nil {
		return v, err
	}
	byTopic := map[string][]store.Ask{}
	for _, a := range asks {
		if store.HomeAsk(a.Kind) {
			// The home chat's question, not its anchor thread's: Today's
			// rows are threads, so it shows in neither Needs you nor Still
			// open; it waits in the home chat, where it was asked.
			continue
		}
		byTopic[a.TopicID] = append(byTopic[a.TopicID], a)
	}
	for _, t := range open {
		if t.ExpiresAt != nil && !t.ExpiresAt.After(now) {
			continue // past its expiry: the next sweep folds it; Today never shows it
		}
		fresh := 0
		var history []ab.Fact
		for _, a := range byTopic[t.ID] {
			if StillOpen(a, now) && history == nil {
				// An aged Ask may have resurfaced: read the facts' history.
				if history, err = s.st.FactHistory(ctx, scope, t.ID); err != nil {
					return v, err
				}
			}
			if StillOpenSince(a, history, now) {
				v.StillOpen = append(v.StillOpen, AskRow{Ask: a, TopicTitle: t.Title})
			} else {
				fresh++
			}
		}
		// Your own next step keeps a thread in Needs you once it is due (the
		// Lookahead); an aged Ask alone does not (it sits in Still open), and
		// neither does an overdue step it already asked about.
		aged := len(byTopic[t.ID]) > fresh
		due := store.DueNow(t.Kind, t.Next, now) && !(aged && store.Overdue(t.Next, now))
		mine := due || (t.State == ab.StateWaitingYou && len(byTopic[t.ID]) == 0)
		switch {
		case fresh > 0 || mine:
			v.NeedsYou = append(v.NeedsYou, t)
		case aged:
			// folded once, in Still open; never listed again in Moving
		case t.Unread() && Fresh(t, now):
			v.Moving = append(v.Moving, t)
		case Stale(t, now):
			v.Quiet++
		}
	}
	rank := func(ts []ab.Topic) {
		sort.SliceStable(ts, func(i, j int) bool { return Rank(ts[i], now) > Rank(ts[j], now) })
	}
	rank(v.NeedsYou)
	rank(v.Moving)
	sort.SliceStable(v.StillOpen, func(i, j int) bool { return v.StillOpen[i].Ask.OpenedAt.Before(v.StillOpen[j].Ask.OpenedAt) })
	closed, err := s.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, States: store.TerminalStates, IncludeArchived: true})
	if err != nil {
		return v, err
	}
	for _, t := range closed {
		if !t.Pinned && t.ClosedAt != nil && !t.ClosedAt.After(now) && now.Sub(*t.ClosedAt) < FoldedWindow {
			v.FoldedToday++
		}
	}
	return v, nil
}
