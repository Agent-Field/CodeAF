package run

import (
	"context"
	"strings"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/home"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
)

// Everything the runner says (home lead-ins, Afi's posts on threads, the
// channel-earn question) is an update in Afi's chief-of-staff voice and must
// pass voice.LintProse(text, voice.Update, ...) against the thread's
// superseded values and the questions already put to the person.

// speakable reports whether text passes the update prose lint.
func speakable(text string, pc voice.ProseContext) bool {
	return strings.TrimSpace(text) != "" && len(voice.LintProse(text, voice.Update, pc)) == 0
}

// reasks reports a question already put to the person on the thread
// (voice rule P2).
func reasks(text string, pc voice.ProseContext) bool {
	for _, v := range voice.LintProse(text, voice.Update, pc) {
		if v.Rule == "P2" {
			return true
		}
	}
	return false
}

// proseContext is what a thread already holds: its superseded values and
// every question asked on it.
func proseContext(ctx context.Context, st *store.Store, scope ab.Scope, topicID string) (voice.ProseContext, error) {
	var pc voice.ProseContext
	hist, err := st.FactHistory(ctx, scope, topicID)
	if err != nil {
		return pc, err
	}
	pc.Superseded = voice.StaleValues(hist)
	asks, err := st.AsksOf(ctx, scope, topicID)
	if err != nil {
		return pc, err
	}
	for _, a := range asks {
		pc.Asked = append(pc.Asked, a.Question)
	}
	return pc, nil
}

// leadIn is the recall line when the signal connects to an open promise on
// the thread, else home.LeadIn, when it passes the lint; else a plain line
// that names no value at all.
func (p *pass) leadIn(ctx context.Context, t ab.Topic, change home.Change, sigID string) (string, error) {
	pc, err := proseContext(ctx, p.r.d.Store, p.scope, t.ID)
	if err != nil {
		return "", err
	}
	recall, err := p.recall(ctx, t, change, sigID)
	if err != nil {
		return "", err
	}
	if speakable(recall, pc) {
		return recall, nil
	}
	if lead := home.LeadIn(t, change); speakable(lead, pc) {
		return lead, nil
	}
	if change.NeedsYouNow {
		return "One of your threads needs you:", nil
	}
	return "An update on one of your threads:", nil
}

// recall names the open promise a later signal on the thread connects to,
// with its due date ("You promised @odile the Q1 partner deck by Fri 4 Dec;
// it needs you now:"). "" when the thread holds no open promise from another
// signal.
func (p *pass) recall(ctx context.Context, t ab.Topic, change home.Change, sigID string) (string, error) {
	open, err := p.r.d.Store.OpenCommitments(ctx, p.scope, store.CommitmentFilter{})
	if err != nil {
		return "", err
	}
	for _, c := range open {
		if c.TopicID != t.ID || c.SourceSignal == sigID {
			continue
		}
		var line string
		switch {
		case c.By == ab.OwnerMe:
			line = "You promised " + who(c.To) + " " + c.What
		case c.To == ab.OwnerMe:
			line = who(c.By) + " promised you " + c.What
		default:
			continue
		}
		if c.DueAt != nil {
			line += " by " + c.DueAt.In(p.r.d.Loc).Format("Mon 2 Jan")
		}
		if change.NeedsYouNow || t.State == ab.StateWaitingYou {
			return line + "; it needs you now:", nil
		}
		return line + "; here's the latest:", nil
	}
	return "", nil
}

// who is a commitment party as spoken: a handle, else "you" for me.
func who(ref string) string {
	if ref == ab.OwnerMe {
		return "you"
	}
	return ref
}

// postItem is the item Afi posts on a thread when its text passes the lint,
// else the kind's template line, else nothing (ok false).
func postItem(it ab.Item, t ab.Topic, pc voice.ProseContext) (ab.Item, bool) {
	if speakable(itemText(it), pc) {
		return it, true
	}
	fb := voice.Fallback(t)
	return fb, speakable(itemText(fb), pc)
}

// itemText is an item's spoken line: its head, then its detail.
func itemText(it ab.Item) string {
	text := ab.Plain(it.Head)
	if d := strings.TrimSpace(ab.Plain(it.Detail)); d != "" {
		text += " " + d
	}
	return text
}
