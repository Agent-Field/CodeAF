package automation

import (
	"context"
	"strings"
)

// LookFunc answers a watch's look in process: a look tool the host provides
// itself rather than one on a conversation's belt (Afi's "afi.signals").
type LookFunc func(ctx context.Context, a Automation) (Sight, error)

// WithLooks is a Runner whose looks at the named Tools are answered by the
// host's own LookFunc; every other look, judgment and piece of work goes to
// the Runner it wraps, under the same spend and approval rules.
type WithLooks struct {
	Runner
	Tools map[string]LookFunc
}

// Look answers a tool look from Tools when it names one, else the Runner.
func (w WithLooks) Look(ctx context.Context, a Automation) (Sight, error) {
	if l := a.Look; l != nil && strings.TrimSpace(l.Command) == "" && strings.TrimSpace(l.Files) == "" {
		if fn, ok := w.Tools[strings.TrimSpace(l.Tool)]; ok && fn != nil {
			return fn(ctx, a)
		}
	}
	return w.Runner.Look(ctx, a)
}
