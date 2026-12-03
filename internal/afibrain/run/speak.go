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

// proseContext is what a thread already holds: its superseded values and
// every question asked on it.
func proseContext(ctx context.Context, st *store.Store, scope ab.Scope, topicID string) (voice.ProseContext, error) {
	var pc voice.ProseContext
	hist, err := st.FactHistory(ctx, scope, topicID)
	if err != nil {
		return pc, err
	}
	for _, f := range hist {
		if !f.Current() && f.Value != "" {
			pc.Superseded = append(pc.Superseded, f.Value)
		}
	}
	asks, err := st.AsksOf(ctx, scope, topicID)
	if err != nil {
		return pc, err
	}
	for _, a := range asks {
		pc.Asked = append(pc.Asked, a.Question)
	}
	return pc, nil
}

// leadIn is home.LeadIn when it passes the lint, else a plain line that
// names no value at all.
func (p *pass) leadIn(ctx context.Context, t ab.Topic, change home.Change) (string, error) {
	pc, err := proseContext(ctx, p.r.d.Store, p.scope, t.ID)
	if err != nil {
		return "", err
	}
	if lead := home.LeadIn(t, change); speakable(lead, pc) {
		return lead, nil
	}
	if change.NeedsYouNow {
		return "One of your threads needs you:", nil
	}
	return "An update on one of your threads:", nil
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
