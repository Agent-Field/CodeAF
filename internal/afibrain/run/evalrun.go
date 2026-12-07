package run

// evalrun.go fills an eval.Run while RunReplay steps (t-brain-7): a
// checkpoint after every step and one per oracle, the pings with their
// signal, Afi's acts, the asks and how often each was shown, the spend by
// day, the model the answers came from, and everything Afi said.

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// ActFileReceipt is the eval act for a receipt Afi filed (a Result post on
// an expense thread).
const ActFileReceipt = "file_receipt"

type signalCtxKey struct{}

// withSignal marks ctx with the signal a home gate decision is about.
func withSignal(ctx context.Context, sig ab.Signal) context.Context {
	return context.WithValue(ctx, signalCtxKey{}, sig)
}

// PingSignal is the signal whose change a Deps.Ping is about, when the
// runner knows it.
func PingSignal(ctx context.Context) (ab.Signal, bool) {
	sig, ok := ctx.Value(signalCtxKey{}).(ab.Signal)
	return sig, ok
}

// evalRec records one replay into an eval.Run.
type evalRec struct {
	run   *eval.Run
	st    *store.Store
	b     *brain.Brain
	loc   *time.Location
	step  int
	due   []Line // the fixture's signal lines not yet ingested, by time
	mu    sync.Mutex
	model string
}

func newEvalRec(out *eval.Run, st *store.Store, b *brain.Brain, loc *time.Location, lines []Line, capUSD float64) *evalRec {
	out.SignalThread, out.ThreadIDs = map[string]string{}, map[string]string{}
	out.SignalStep, out.SpendByDay = map[string]int{}, map[string]float64{}
	out.CapUSD = capUSD
	rec := &evalRec{run: out, st: st, b: b, loc: loc}
	for _, l := range lines {
		if l.T == LineSignal {
			rec.due = append(rec.due, l)
		}
	}
	sort.SliceStable(rec.due, func(i, j int) bool { return occurred(rec.due[i]).Before(occurred(rec.due[j])) })
	return rec
}

func occurred(l Line) time.Time {
	if !l.Signal.OccurredAt.IsZero() {
		return l.Signal.OccurredAt
	}
	return l.At
}

// beforeStep numbers the step and stamps the signals it will ingest.
func (e *evalRec) beforeStep(now time.Time) {
	e.step++
	for len(e.due) > 0 && !occurred(e.due[0]).After(now) {
		id := e.due[0].Signal.ExternalID
		if _, ok := e.run.SignalStep[id]; !ok {
			e.run.SignalStep[id] = e.step
		}
		e.due = e.due[1:]
	}
}

// afterStep books the step's spend and takes its checkpoint.
func (e *evalRec) afterStep(ctx context.Context, now time.Time, res wire.StepResult) error {
	e.run.SpendUSD += res.SpendUSD
	e.run.SpendByDay[now.In(e.loc).Format("2006-01-02")] += res.SpendUSD
	return e.checkpoint(ctx, "", now)
}

// ping records a delivered ping (the runner's Deps.Ping).
func (e *evalRec) ping(ctx context.Context, threadID, leadIn string, now time.Time) {
	p := eval.Ping{At: now, Step: e.step, ThreadID: threadID, Text: leadIn}
	if sig, ok := PingSignal(ctx); ok {
		p.SignalID = sig.ExternalID
	}
	e.run.Pings = append(e.run.Pings, p)
}

// checkpoint snapshots what the person would see now.
func (e *evalRec) checkpoint(ctx context.Context, name string, now time.Time) error {
	cp := eval.Checkpoint{Name: name, At: now, Step: e.step, Rows: map[string]wire.ThreadRow{}, Threads: map[string]eval.ThreadSnap{}}
	var err error
	if cp.Today, err = e.b.Today(ctx, replayScope); err != nil {
		return err
	}
	if cp.Home, err = e.home(ctx); err != nil {
		return err
	}
	rows, err := e.b.Threads(ctx, replayScope, wire.ThreadsListParams{IncludeDone: true})
	if err != nil {
		return err
	}
	for _, rw := range rows {
		cp.Rows[rw.ID] = rw
	}
	chans, err := e.b.Channels(ctx, replayScope, wire.ChannelsListParams{})
	if err != nil {
		return err
	}
	cp.Channels = chans.Channels
	props, err := e.st.Proposals(ctx, replayScope)
	if err != nil {
		return err
	}
	for _, p := range props {
		if p.Status == store.ProposalPending {
			cp.Proposed = append(cp.Proposed, p.Name)
		}
	}
	if cp.Threads, err = e.threads(ctx); err != nil {
		return err
	}
	e.run.Checkpoints = append(e.run.Checkpoints, cp)
	return nil
}

// home is the whole home chat so far.
func (e *evalRec) home(ctx context.Context) ([]wire.HomeItem, error) {
	var out []wire.HomeItem
	var after int64
	for {
		page, err := e.b.HomeItems(ctx, replayScope, wire.HomeItemsParams{AfterSeq: after, Limit: 200})
		if err != nil {
			return nil, err
		}
		if len(page.Items) == 0 {
			return out, nil
		}
		out = append(out, page.Items...)
		after = page.Items[len(page.Items)-1].Seq
	}
}

// threads snapshots every thread with its current and superseded slots.
func (e *evalRec) threads(ctx context.Context) (map[string]eval.ThreadSnap, error) {
	cols, err := e.st.ListTopics(ctx, replayScope, store.ListFilter{Class: ab.ClassCollection, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, c := range cols {
		names[c.ID] = c.Title
	}
	all, err := e.st.ListTopics(ctx, replayScope, store.ListFilter{Class: ab.ClassCase, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	out := make(map[string]eval.ThreadSnap, len(all))
	for _, t := range all {
		hist, err := e.st.FactHistory(ctx, replayScope, t.ID)
		if err != nil {
			return nil, err
		}
		s := eval.ThreadSnap{ID: t.ID, Key: t.Key, Title: t.Title, State: string(t.State), Slots: map[string]string{},
			Superseded: map[string][]string{}, SupersededAt: map[string]time.Time{}, Channel: names[t.Channel],
			ExpiresAt: t.ExpiresAt, Follows: t.Follows}
		for _, f := range hist {
			switch {
			case f.Current():
				s.Slots[f.Slot] = f.Value
			default:
				s.Superseded[f.Slot] = append(s.Superseded[f.Slot], f.Value)
				if f.InvalidAt != nil {
					s.SupersededAt[f.Value] = *f.InvalidAt
				}
			}
		}
		out[t.ID] = s
		e.run.ThreadIDs[t.Key] = t.ID
	}
	return out, nil
}

// finish fills what the whole week shows: where each signal landed, the
// asks and how often each was shown, Afi's acts and what it said.
func (e *evalRec) finish(ctx context.Context, h *replay, texts []SpokenText) error {
	for _, l := range h.lines {
		if l.T != LineSignal {
			continue
		}
		sig, err := h.signalOf(ctx, *l.Signal)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if _, topic, err := e.st.SignalTriage(ctx, replayScope, sig.ID); err == nil && topic != "" {
			e.run.SignalThread[l.Signal.ExternalID] = topic // an engine id (eval.Run: not a key in ThreadIDs)
		} else if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	home, err := e.home(ctx)
	if err != nil {
		return err
	}
	all, err := e.st.ListTopics(ctx, replayScope, store.ListFilter{Class: ab.ClassCase, IncludeArchived: true})
	if err != nil {
		return err
	}
	for _, t := range all {
		asks, err := e.st.AsksOf(ctx, replayScope, t.ID)
		if err != nil {
			return err
		}
		for _, a := range asks {
			e.run.Asks = append(e.run.Asks, askShow(a, home))
		}
		posts, err := e.st.Posts(ctx, replayScope, t.ID, 0, 0)
		if err != nil {
			return err
		}
		for _, p := range posts {
			if p.Author == ab.AuthorAfi && p.Kind == ab.PostResult && t.Kind == ab.KindExpense {
				e.run.Acts = append(e.run.Acts, eval.Act{At: p.At, Type: ActFileReceipt, ThreadID: t.ID, Text: itemText(p.Item)})
			}
		}
	}
	sort.SliceStable(e.run.Asks, func(i, j int) bool { return e.run.Asks[i].At.Before(e.run.Asks[j].At) })
	sort.SliceStable(e.run.Acts, func(i, j int) bool { return e.run.Acts[i].At.Before(e.run.Acts[j].At) })
	// The home chat (lead-ins, rundowns, replies) is read from the
	// checkpoints; posts and questions are said on threads.
	for _, tx := range texts {
		if tx.Kind == TextLeadIn {
			continue
		}
		e.run.Spoken = append(e.run.Spoken, eval.Spoken{At: tx.At, Register: eval.RegUpdate, ThreadID: tx.ThreadID, Text: tx.Text})
	}
	e.mu.Lock()
	e.run.Model = e.model
	e.mu.Unlock()
	return nil
}

// askShow is an Ask with the home rows that showed it while it was open.
func askShow(a store.Ask, home []wire.HomeItem) eval.AskShow {
	s := eval.AskShow{ID: a.ID, ThreadID: a.TopicID, Question: a.Question, At: a.OpenedAt, Answered: a.AnsweredAt != nil}
	end := a.AnsweredAt
	if end == nil {
		end = a.ClosedAt
	}
	for _, it := range home {
		if it.Type != wire.HomeThreadRow || it.ThreadID != a.TopicID || it.At.Before(a.OpenedAt) || end != nil && it.At.After(*end) {
			continue
		}
		if s.Shown == 0 {
			s.At = it.At
		}
		s.Shown++
	}
	return s
}

// modelOf records the model id the answers report.
type modelOf struct {
	inner triage.Completer
	rec   *evalRec
}

func (m modelOf) Rates(ctx context.Context) (triage.Rates, error) { return m.inner.Rates(ctx) }

func (m modelOf) Complete(ctx context.Context, req triage.StructuredRequest) ([]byte, triage.Usage, error) {
	raw, u, err := m.inner.Complete(ctx, req)
	if u.Model = strings.TrimSpace(u.Model); u.Model != "" {
		m.rec.mu.Lock()
		m.rec.model = u.Model
		m.rec.mu.Unlock()
	}
	return raw, u, err
}
