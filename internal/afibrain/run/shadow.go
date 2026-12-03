package run

// shadow.go is shadow mode (AFI-EVAL §5, owner opt-in): the brain reads and
// decides on real mail, but nothing reaches the person or the world. A ping
// is only a would-have-pinged row, and each day ends in one line of counts.

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/policy"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
)

// WouldPing is shadow mode's Deps.Ping: it records the day and the thread
// id of a ping that would have gone out (store.RecordWouldPing) and
// notifies nobody. The lead-in is dropped unread.
func WouldPing(st *store.Store, loc *time.Location) func(ctx context.Context, scope ab.Scope, threadID, leadIn string) error {
	if loc == nil {
		loc = time.Local
	}
	return func(ctx context.Context, scope ab.Scope, threadID, _ string) error {
		day := atOf(ctx, st).In(loc).Format("2006-01-02")
		return st.RecordWouldPing(ctx, scope, day, threadID)
	}
}

// atOf is the step's time (Step runs under store.WithAt(now)), else the
// store clock.
func atOf(ctx context.Context, st *store.Store) time.Time {
	if at, ok := store.AtOf(ctx); ok {
		return at
	}
	return st.Now()
}

// Summary is one day in shadow mode, in counts only.
type Summary struct {
	Day       string `json:"day"`
	Topics    int    `json:"topics"`
	NeedsYou  int    `json:"needsYou"`
	WouldPing int    `json:"wouldPing"`
	// Violations counts the hard invariants the store can show: superseded
	// values spoken after they were superseded (home rows and Afi's posts
	// that day), nags (an open Ask shown more than twice), pings over the
	// daily cap, expired threads still open, and voice-lint failures in what
	// Afi said that day.
	Violations int `json:"violations"`
}

// DailySummary is the summary of the person's local day holding at, as of at.
func (r *Runner) DailySummary(ctx context.Context, scope ab.Scope, at time.Time) (Summary, error) {
	if !scope.Valid() {
		return Summary{}, ab.ErrScopeWall
	}
	st := r.d.Store
	local := at.In(r.d.Loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, r.d.Loc)
	s := Summary{Day: r.day(at)}
	open, err := st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		return s, err
	}
	s.Topics = len(open)
	for _, t := range open {
		if t.ExpiresAt != nil && !t.ExpiresAt.After(at) {
			s.Violations++ // expired, still open
		}
	}
	today, err := r.d.Topics.Today(ctx, scope, at)
	if err != nil {
		return s, err
	}
	s.NeedsYou = len(today.NeedsYou)
	if s.WouldPing, err = st.WouldPingsOn(ctx, scope, s.Day); err != nil {
		return s, err
	}
	pings, err := st.PingsOn(ctx, scope, s.Day)
	if err != nil {
		return s, err
	}
	s.Violations += max(0, max(pings, s.WouldPing)-policy.MaxPingsPerDay)
	asks, err := st.OpenAsks(ctx, scope)
	if err != nil {
		return s, err
	}
	for _, a := range asks {
		// A nag: an Ask shown more than twice, counted on the day it was
		// shown again.
		if a.ShownCount > 2 && a.LastShownAt != nil && !a.LastShownAt.Before(start) && !a.LastShownAt.After(at) {
			s.Violations++
		}
	}
	spoken, err := r.saidOn(ctx, scope, start, at)
	if err != nil {
		return s, err
	}
	for _, x := range spoken {
		pc, err := proseAsOf(ctx, st, scope, x.threadID, x.at)
		if err != nil {
			return s, err
		}
		leaked := false
		for _, v := range pc.Superseded {
			if containsValue(x.text, v) {
				leaked = true
				break
			}
		}
		if leaked || len(voice.LintProse(x.text, voice.Update, pc)) > 0 {
			s.Violations++
		}
	}
	return s, nil
}

// containsValue reports v in text as a whole value: not inside a longer
// word or number ("1" is not in "10", "Mon" is not in "Monday").
func containsValue(text, v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	for i := 0; ; {
		j := strings.Index(text[i:], v)
		if j < 0 {
			return false
		}
		j += i
		end := j + len(v)
		if !wordRune(text, j-1) && !wordRune(text, end) {
			return true
		}
		i = j + 1
	}
}

// wordRune reports a letter or digit byte at i (false out of range).
func wordRune(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	c := s[i]
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// said is one thing Afi said on a thread.
type said struct {
	threadID, text string
	at             time.Time
}

// saidOn is what Afi said between start and end: home-row lead-ins and its
// posts on threads.
func (r *Runner) saidOn(ctx context.Context, scope ab.Scope, start, end time.Time) ([]said, error) {
	st := r.d.Store
	var out []said
	chat, err := st.HomeChat(ctx, scope)
	if err != nil {
		return nil, err
	}
	before := int64(math.MaxInt64)
	for {
		items, err := st.HomeItems(ctx, scope, chat.ID, 0, before, store.MaxHomePage)
		if err != nil {
			return nil, err
		}
		older := len(items) == 0
		for _, it := range items { // newest first
			before = it.Seq
			if it.At.Before(start) {
				older = true
				break
			}
			if it.At.After(end) || it.Author != ab.AuthorAfi || it.TopicID == "" || strings.TrimSpace(it.LeadIn) == "" {
				continue
			}
			out = append(out, said{threadID: it.TopicID, text: it.LeadIn, at: it.At})
		}
		if older || len(items) < store.MaxHomePage {
			break
		}
	}
	all, err := st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	for _, t := range all {
		if t.LastPostAt == nil || t.LastPostAt.Before(start) {
			continue
		}
		posts, err := st.Posts(ctx, scope, t.ID, 0, 0)
		if err != nil {
			return nil, err
		}
		for _, p := range posts {
			if p.Author == ab.AuthorAfi && !p.At.Before(start) && !p.At.After(end) {
				out = append(out, said{threadID: t.ID, text: itemText(p.Item), at: p.At})
			}
		}
	}
	return out, nil
}

// proseAsOf is what a thread held just before at: the values superseded
// before then and the questions asked before then.
func proseAsOf(ctx context.Context, st *store.Store, scope ab.Scope, topicID string, at time.Time) (voice.ProseContext, error) {
	var pc voice.ProseContext
	hist, err := st.FactHistory(ctx, scope, topicID)
	if err != nil {
		return pc, err
	}
	cur := map[string]bool{}
	for _, f := range hist {
		if f.InvalidAt == nil || !f.InvalidAt.Before(at) {
			cur[f.Value] = true
		}
	}
	for _, f := range hist {
		if f.InvalidAt != nil && f.InvalidAt.Before(at) && f.Value != "" && !cur[f.Value] {
			pc.Superseded = append(pc.Superseded, f.Value)
		}
	}
	asks, err := st.AsksOf(ctx, scope, topicID)
	if err != nil {
		return pc, err
	}
	for _, a := range asks {
		if a.OpenedAt.Before(at) {
			pc.Asked = append(pc.Asked, a.Question)
		}
	}
	return pc, nil
}

// AppendShadowLog appends the day's one line, counts only, to path (0600).
func AppendShadowLog(path string, s Summary) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	_, err = fmt.Fprintf(f, "%s topics=%d needs_you=%d would_ping=%d violations=%d\n", s.Day, s.Topics, s.NeedsYou, s.WouldPing, s.Violations)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
