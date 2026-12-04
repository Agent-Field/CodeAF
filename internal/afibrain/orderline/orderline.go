// Package orderline keeps a reminder's or a watch's said line in Afi's Today
// as current truth: ONE THREAD PER ORDER, its fact the line it last said,
// updated in place when it says another, and gone once the person dismissed
// it, in the Inbox or in Today.
//
// It is a projection, never a second store. The app reads each order's latest
// said line off the order's own runs (cmd/codeaf/apporders_said.go) and puts it
// here, the way the Inbox item is read off the same run. A thread is said to
// the person through typed evidence only: a step of theirs, due when the line
// was said, so Today's Needs you lists it (store.DueNow) and nothing nags: no
// question is asked, no ping is sent, and the same run put twice changes
// nothing.
package orderline

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
)

// Line is one order's latest said line.
type Line struct {
	// Order is the order's id; Title its short name, the thread's title.
	Order, Title string
	// Text is the line it said.
	Text string
	// Run is the run that said it, and At when.
	Run int64
	At  time.Time
}

// Placed is what Put did.
type Placed struct {
	// TopicID is the line's thread, when it is in Today.
	TopicID string
	// Dismissed: the person already dismissed this run's line in Today; it
	// is not put back, and the app treats it as dismissed everywhere.
	Dismissed bool
}

// Key is an order's thread key.
func Key(order string) string { return "order:" + strings.TrimSpace(order) + ":said" }

// target is the source link of one run's line: the Inbox item's own id.
func target(order string, run int64) string {
	return "order:" + strings.TrimSpace(order) + "/said-" + strconv.FormatInt(run, 10)
}

// Put puts l on its order's thread in the person's scope.
func Put(ctx context.Context, st *store.Store, l Line) (Placed, error) {
	scope := ab.ScopePersonal
	key, link := Key(l.Order), target(l.Order, l.Run)
	latest, err := st.LatestByKey(ctx, scope, key)
	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		return Placed{}, err
	case carries(latest, link) && !latest.State.Open():
		return Placed{Dismissed: true}, nil
	case carries(latest, link):
		return Placed{TopicID: latest.ID}, nil
	}
	at := l.At
	if at.IsZero() {
		at = st.Now()
	}
	title := strings.TrimSpace(l.Title)
	if title == "" {
		title = strings.TrimSpace(l.Text)
	}
	// Reopen: a thread the person marked done takes the order's next line
	// back in place; a dismissed one is followed by a new thread.
	applied, err := topics.New(st).Apply(ctx, scope, topics.Update{
		Key: key, Title: title, Kind: ab.KindGeneric, At: at, Reopen: true,
		Facts: []store.FactInput{{Slot: "status", Value: strings.TrimSpace(l.Text)}},
		Next:  ab.Next{Step: "read it", Owner: ab.OwnerMe, DueAt: &at},
		Links: []ab.Link{{Label: "the line it said", Target: link}},
	})
	if err != nil {
		return Placed{}, err
	}
	return Placed{TopicID: applied.Topic.ID}, nil
}

// Close takes an order's line out of Today: dismissed in the Inbox, or the
// order says no line any more. An order with no open thread is left as it is.
func Close(ctx context.Context, st *store.Store, order string) error {
	return CloseUpTo(ctx, st, order, math.MaxInt64)
}

// CloseUpTo closes an order's thread only while the newest line it shows was
// said by run or an earlier run: retiring an older line never takes a newer
// one out of Today.
func CloseUpTo(ctx context.Context, st *store.Store, order string, run int64) error {
	scope := ab.ScopePersonal
	t, err := st.FindOpenByKey(ctx, scope, Key(order))
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if newestRun(t, order) > run {
		return nil
	}
	_, err = st.UpdateTopic(ctx, scope, t.ID, t.Rev, func(x *ab.Topic) error {
		x.State = ab.StateDismissed
		return nil
	})
	return err
}

// Open is the orders whose line is open in Today.
func Open(ctx context.Context, st *store.Store) ([]string, error) {
	open, err := st.ListTopics(ctx, ab.ScopePersonal, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		return nil, err
	}
	var orders []string
	for _, t := range open {
		if rest, ok := strings.CutPrefix(t.Key, "order:"); ok {
			if order, ok := strings.CutSuffix(rest, ":said"); ok {
				orders = append(orders, order)
			}
		}
	}
	return orders, nil
}

// newestRun is the newest run whose line t carries.
func newestRun(t ab.Topic, order string) int64 {
	prefix := target(order, 0)
	prefix = prefix[:len(prefix)-1]
	var newest int64
	for _, s := range t.Sources {
		if n, err := strconv.ParseInt(strings.TrimPrefix(s.Target, prefix), 10, 64); err == nil && strings.HasPrefix(s.Target, prefix) && n > newest {
			newest = n
		}
	}
	return newest
}

func carries(t ab.Topic, link string) bool {
	for _, s := range t.Sources {
		if s.Target == link {
			return true
		}
	}
	return false
}
