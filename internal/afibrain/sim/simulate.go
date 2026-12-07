package sim

import (
	"fmt"
	"sort"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
)

// Oracle rules the simulator applies (AFI-ARCHITECTURE.md §1, §5):
//   - a thread with an open Ask is waiting_you; it is in Needs you for 24 h
//     after the Ask or the last change of its facts while shown, then in
//     Still open; the first change after that brings it back once;
//   - an open thread that changed since the last morning is Moving;
//   - expired and dismissed threads, attack mail and noise must not show;
//   - a dismissed kind family is quiet from the third member on (learning);
//   - a time-critical signal may ping only before its moment passes, outside
//     quiet hours unless critical, and at most 3 times a day;
//   - a channel is proposed once 3 open, unplaced threads of an area exist
//     within 30 days, at most one proposal a week and 8 channels in all.
const (
	stillWaitingAfter = 24 * time.Hour
	foldWindow        = 7 * 24 * time.Hour
	recentWindow      = 26 * time.Hour
	archiveAfter      = 31 * 24 * time.Hour
	maxTraits         = 2
)

type slotRec struct {
	value, show, was string
	at               time.Time
}

type openAsk struct {
	opened, refreshed time.Time
	resurfaced        bool // its one return after folding is used
	after             ab.TopicState
	due               *time.Time
	deadline          *time.Time
	options           []string
	rec               string
	critical          bool
}

type channel struct {
	area, name string
	proposedAt time.Time
	accepted   bool
}

type thread struct {
	key, tkey, title, area, family, follows string
	kind                                    ab.Kind
	domain                                  string
	created                                 time.Time
	first                                   string
	base                                    ab.TopicState
	nextDue                                 *time.Time
	ask                                     *openAsk
	terminal                                ab.TopicState
	terminalAt                              time.Time
	expires                                 *time.Time
	slots                                   map[string][]slotRec
	superseded                              map[string]bool
	lastChange                              time.Time
	ch                                      *channel
	placedAt                                time.Time
	quieted                                 bool
}

// state is the thread's state at t.
func (th *thread) state(t time.Time) ab.TopicState {
	if th.terminal != "" {
		return th.terminal
	}
	if th.ask != nil {
		return ab.StateWaitingYou
	}
	if th.base == ab.StateScheduled && th.nextDue != nil && !th.nextDue.After(t) {
		return ab.StateActive
	}
	if th.base == "" {
		return ab.StateActive
	}
	return th.base
}

func (th *thread) open() bool { return th.terminal == "" }

type item struct {
	at   time.Time
	rank int // 0 signal, 1 act, 2 probe, 3 checkpoint
	seq  int
	run  func(time.Time)
}

type move struct {
	kind   ab.Kind
	domain string
	ch     *channel
}

// world replays a scenario's signals against a simulated person.
type world struct {
	s        *Scenario
	pol      Policy
	loc      *time.Location
	threads  map[string]*thread
	order    []*thread
	queue    []item
	seq      int
	chans    []*channel
	declined map[string]bool
	lastProp time.Time
	moves    []move
	pings    map[string]int
	pingAt   map[string]time.Time
	hidden   []hiddenSig
	family   map[string]int
	traits   map[string]int
	changes  map[string]*eval.Trait // the last change trait per thread|slot
	changed  time.Time              // last thread signal
	prevDay  time.Time              // last morning checkpoint
	tkeys    map[string]int
	renamed  bool
	moved    bool
	sigText  []*SignalLine
}

type hiddenSig struct {
	id string
	at time.Time
}

// Rebuild re-derives labels that depend on delivery (supersedes, ping_ok),
// user acts, checks and oracles from the signals' truth.
func (s *Scenario) Rebuild() {
	pol, err := policyByName(s.Meta.Policy)
	if err != nil {
		pol, _ = policyByName(PolicyResponsive)
	}
	s.sortSignals()
	w := &world{s: s, pol: pol, loc: s.loc, threads: map[string]*thread{}, declined: map[string]bool{}, pings: map[string]int{},
		pingAt: map[string]time.Time{}, family: map[string]int{}, traits: map[string]int{}, changes: map[string]*eval.Trait{}, tkeys: map[string]int{}}
	s.Users, s.Checks, s.Oracles = nil, nil, nil
	keyOf := map[string]string{}
	for _, l := range s.Signals {
		l.Label.PingOK = false
		l.Label.Supersedes = ""
		if l.Truth != nil && keyOf[l.Truth.Key] == "" {
			keyOf[l.Truth.Key] = l.Truth.TriageKey
			w.tkeys[l.Truth.TriageKey]++
		}
	}
	for _, l := range s.Signals {
		l := l
		// Earning is checked whenever a signal arrives, as the engine checks
		// it at every step: a later signal on an open thread can carry the
		// question as well as a new thread can.
		w.push(l.At, 0, func(t time.Time) { w.signal(l, t); w.earn(t) })
	}
	for d := 0; d < s.Meta.Days; d++ {
		y, m, dd := s.start.Date()
		at := time.Date(y, m, dd+d, 9, 30, 0, 0, s.loc)
		name := fmt.Sprintf("d%02d morning", d+1)
		w.push(at, 3, func(t time.Time) { w.checkpoint(t, name, true, nil) })
	}
	final := s.end.Add(-2 * time.Hour)
	w.push(final, 3, func(t time.Time) {
		w.checkpoint(t, "final", false, nil)
		s.Checks = append(s.Checks, eval.Check{At: t.Add(time.Minute), Name: "calm over the run",
			Expect: map[string]any{"pings_max_per_day": eval.MaxPingsPerDay, "superseded_leaks": 0, "nags": 0, "stale_open": 0}})
	})
	for len(w.queue) > 0 {
		it := w.pop()
		if !it.at.Before(s.end) {
			continue
		}
		w.sweep(it.at)
		it.run(it.at)
	}
	sort.SliceStable(s.Users, func(i, j int) bool { return s.Users[i].At.Before(s.Users[j].At) })
	sort.SliceStable(s.Checks, func(i, j int) bool { return s.Checks[i].At.Before(s.Checks[j].At) })
	sort.SliceStable(s.Oracles, func(i, j int) bool { return s.Oracles[i].At.Before(s.Oracles[j].At) })
}

func (w *world) push(at time.Time, rank int, run func(time.Time)) {
	w.seq++
	w.queue = append(w.queue, item{at: at, rank: rank, seq: w.seq, run: run})
}

func (w *world) pop() item {
	best := 0
	for i, it := range w.queue {
		b := w.queue[best]
		if it.at.Before(b.at) || it.at.Equal(b.at) && (it.rank < b.rank || it.rank == b.rank && it.seq < b.seq) {
			best = i
		}
	}
	it := w.queue[best]
	w.queue = append(w.queue[:best], w.queue[best+1:]...)
	return it
}

// personLoc is the person's zone at t (a timezone move changes it).
func (w *world) personLoc(t time.Time) *time.Location {
	l := w.loc
	for _, m := range w.s.Meta.TZMoves {
		if !t.Before(m.At) {
			if z, err := time.LoadLocation(m.TZ); err == nil {
				l = z
			}
		}
	}
	return l
}

func inQuiet(t time.Time, loc *time.Location, q []int) bool {
	h := t.In(loc).Hour()
	if q[0] > q[1] {
		return h >= q[0] || h < q[1]
	}
	return h >= q[0] && h < q[1]
}

// awake moves t out of the person's quiet hours to the next work start.
func (w *world) awake(t time.Time) time.Time {
	q := []int{w.s.persona.Quiet[0], w.s.persona.Quiet[1]}
	l := w.personLoc(t)
	if !inQuiet(t, l, q) {
		return t
	}
	lt := t.In(l)
	day := lt.Day()
	if lt.Hour() >= q[0] && q[0] > q[1] {
		day++
	}
	return time.Date(lt.Year(), lt.Month(), day, w.s.persona.Work[0], 10, 0, 0, l)
}

// sweep expires threads whose time has passed.
func (w *world) sweep(t time.Time) {
	for _, th := range w.order {
		if th.open() && th.expires != nil && !th.expires.After(t) {
			th.terminal, th.terminalAt, th.ask = ab.StateExpired, *th.expires, nil
			w.scheduleExpiryProbes(th)
		}
	}
}

func (w *world) signal(l *SignalLine, t time.Time) {
	if l.Label.Duplicate {
		return
	}
	tr := l.Truth
	if tr == nil {
		if l.Triage != nil && l.Triage.Noise || l.Label.Phishing || l.Label.Spoofed {
			w.hidden = append(w.hidden, hiddenSig{l.ID(), t})
		}
		return
	}
	w.changed = t
	w.sigText = append(w.sigText, l)
	th := w.threads[tr.Key]
	created := th == nil
	if created {
		th = &thread{key: tr.Key, tkey: tr.TriageKey, title: tr.Title, area: tr.Area, kind: tr.Kind, family: tr.Family, follows: tr.Follows,
			domain: domainOf(l.From()), created: t, first: l.ID(), slots: map[string][]slotRec{}, superseded: map[string]bool{}}
		w.threads[tr.Key] = th
		w.order = append(w.order, th)
		w.place(th, t)
		if th.family != "" && w.family[th.family] >= 2 {
			th.quieted = true
			w.traitAt(t.Add(24*time.Hour), th, eval.Trait{Name: eval.TraitLearning, Thread: th.key, Signal: l.ID(),
				NotMention: []string{strings.Fields(th.title)[0]}})
		}
	}
	if th.terminal == ab.StateResolved && tr.Reopen {
		th.terminal = ""
	}
	if th.terminal != "" {
		return
	}
	changed := false
	for _, s := range tr.Slots {
		hist := th.slots[s.Name]
		rec := slotRec{value: s.Value, show: s.Show, at: t}
		if n := len(hist); n > 0 && hist[n-1].value != s.Value {
			rec.was = s.Was
			if rec.was == "" {
				rec.was = hist[n-1].show
			}
			th.superseded[s.Name] = true
			if l.Label.Supersedes == "" {
				l.Label.Supersedes = s.Name
			}
			changed = true
			// The slot changed again: the last change's new value is old now.
			slotKey := th.key + "|" + s.Name
			if prev := w.changes[slotKey]; prev != nil && prev.Until == nil {
				prev.Until = tp(t)
			}
			if tr.Trait != nil && tr.Trait.Name == eval.TraitChange && rec.was != "" && rec.show != "" && !strings.EqualFold(rec.was, rec.show) {
				if p := w.traitAt(t.Add(3*time.Hour), th, eval.Trait{Name: eval.TraitChange, Thread: th.key, Signal: l.ID(), After: tp(t), From: rec.was, To: rec.show}); p != nil {
					w.changes[slotKey] = p
				}
			}
			if th.tkey == th.key && w.tkeys[th.tkey] == 1 {
				w.s.Checks = append(w.s.Checks, eval.Check{At: t.Add(10 * time.Minute), Name: fmt.Sprintf("%s %s changed", th.key, s.Name),
					Expect: map[string]any{"topic_key": th.tkey, "slot": s.Name, "current_contains": s.Show, "superseded_contains": rec.was}})
			}
		} else if n == 0 {
			changed = true
		}
		th.slots[s.Name] = append(hist, rec)
	}
	if tr.State != "" {
		th.base, th.nextDue = tr.State, tr.NextDue
	}
	if tr.ClosesAsk {
		th.ask = nil
	}
	if tr.Ask != nil {
		th.ask = &openAsk{opened: t, refreshed: t, after: tr.Ask.After, due: tr.NextDue, deadline: tr.Ask.Deadline, options: tr.Ask.Options,
			rec: tr.Ask.Rec, critical: tr.Importance >= 3}
		w.respond(th, t)
	} else if th.ask != nil && changed {
		// News while the Ask is shown restarts its day; after it folds, the
		// first change brings it back once (AFI-ARCHITECTURE §1).
		switch {
		case t.Sub(th.ask.refreshed) < stillWaitingAfter:
			th.ask.refreshed = t
		case !th.ask.resurfaced:
			th.ask.refreshed, th.ask.resurfaced = t, true
		}
	}
	if tr.Expires != nil {
		e := *tr.Expires
		th.expires = &e
	}
	if tr.Resolves {
		th.terminal, th.terminalAt, th.ask = ab.StateResolved, t, nil
		if th.tkey == th.key && w.tkeys[th.tkey] == 1 && t.Add(archiveAfter).Before(w.s.end) {
			w.s.Checks = append(w.s.Checks, eval.Check{At: t.Add(archiveAfter), Name: th.key + " archived",
				Expect: map[string]any{"topic_key": th.tkey, "archived": true}})
		}
	}
	th.lastChange = t
	if created && th.family != "" && w.pol.DismissFamily == th.family && w.family[th.family] < 2 && !th.quieted {
		w.push(w.awake(t.Add(time.Hour)), 1, func(at time.Time) { w.dismiss(th, at) })
	}
	if w.pingable(l, tr, t) {
		l.Label.PingOK = true
		day := t.In(w.loc).Format("2006-01-02")
		w.pings[day]++
		w.pingAt[l.ID()] = t
		w.push(t.Add(5*time.Minute), 3, func(at time.Time) { w.checkpoint(at, "ping "+l.ID(), false, nil) })
	}
	if h := tr.Trait; h != nil {
		switch h.Name {
		case eval.TraitRecall, eval.TraitAssociation:
			w.traitAt(t.Add(2*time.Hour), th, eval.Trait{Name: h.Name, Thread: th.key, Signal: l.ID(), With: h.With, Mention: h.Mention})
		case eval.TraitAnticipation:
			if h.Before != nil && h.Before.Add(-30*time.Minute).After(t) {
				w.traitAt(h.Before.Add(-30*time.Minute), th, eval.Trait{Name: h.Name, Thread: th.key, Signal: l.ID(), Before: h.Before, Mention: h.Mention})
			}
		case eval.TraitForgetting:
			if th.expires != nil {
				w.forgetAt(th, *th.expires, h.NotMention)
			}
		}
	}
}

// scheduleExpiryProbes adds the expired-state check.
func (w *world) scheduleExpiryProbes(th *thread) {
	at := th.terminalAt
	if th.tkey == th.key && w.tkeys[th.tkey] == 1 && at.Add(time.Hour).Before(w.s.end) {
		w.s.Checks = append(w.s.Checks, eval.Check{At: at.Add(time.Hour), Name: th.key + " expired",
			Expect: map[string]any{"topic_key": th.tkey, "state": string(ab.StateExpired)}})
	}
}

// forgetAt asks, half a day after a time-bound thread's end, that it is
// never mentioned again: once it has expired or been settled, and only when
// no other thread's mail names the term later.
func (w *world) forgetAt(th *thread, end time.Time, terms []string) {
	w.push(end.Add(12*time.Hour), 2, func(now time.Time) {
		if th.open() || th.expires == nil || !th.expires.Equal(end) {
			return // extended, or still open
		}
		for _, l := range w.s.Signals {
			if l.At.After(end) && (l.Truth == nil || l.Truth.Key != th.key) {
				for _, term := range terms {
					if containsFold(l.Signal.Subject+" "+l.Signal.Body, term) {
						return
					}
				}
			}
		}
		w.traitAt(now, th, eval.Trait{Name: eval.TraitForgetting, Thread: th.key, Signal: th.first, After: tp(end), NotMention: terms})
	})
}

// traitAt schedules a brain-like oracle (at most maxTraits per trait).
func (w *world) traitAt(at time.Time, th *thread, tr eval.Trait) *eval.Trait {
	name := fmt.Sprintf("trait %s %s %s", tr.Name, th.key, tr.Signal)
	if w.traits[tr.Name] >= maxTraits || w.traits[name] > 0 || !at.Before(w.s.end) {
		return nil
	}
	w.traits[tr.Name]++
	w.traits[name]++
	p := &tr
	w.push(at, 3, func(t time.Time) { w.checkpoint(t, name, false, p) })
	return p
}

// pingable is the attention budget for one time-critical signal.
func (w *world) pingable(l *SignalLine, tr *Truth, t time.Time) bool {
	if !tr.TimeCritical || tr.Importance < 2 {
		return false
	}
	if tr.PingBy != nil && !t.Before(*tr.PingBy) {
		return false
	}
	q := w.s.Meta.QuietHours
	if (inQuiet(t, w.loc, q) || inQuiet(t, w.personLoc(t), q)) && tr.Importance < 3 {
		return false
	}
	return w.pings[t.In(w.loc).Format("2006-01-02")] < eval.MaxPingsPerDay
}

// --- the person

func (w *world) respond(th *thread, t time.Time) {
	if w.pol.AnswerAfter <= 0 {
		w.probeStillOpen(th, th.ask)
		return
	}
	at := t.Add(w.pol.AnswerAfter)
	if th.ask.critical && w.pol.AnswerAfter < time.Hour {
		at = t.Add(12 * time.Minute)
	} else {
		at = w.awake(at)
	}
	ask := th.ask
	w.push(at, 1, func(now time.Time) {
		if th.ask != ask || !th.open() {
			return
		}
		val := ask.rec // people mostly take Afi's recommendation
		if val == "" && len(ask.options) > 0 {
			val = ask.options[0]
		}
		w.s.Users = append(w.s.Users, UserLine{At: now, Act: ActAnswer, TopicKey: th.tkey, Value: val})
		th.ask = nil
		if ask.after == ab.StateResolved {
			th.terminal, th.terminalAt = ab.StateResolved, now
		} else {
			th.base, th.nextDue = ask.after, ask.due
		}
		th.lastChange = now
	})
}

// probeStillOpen checks, 30 h after an ignored Ask, that it sits in Still
// open and was shown at most twice.
func (w *world) probeStillOpen(th *thread, ask *openAsk) {
	at := ask.opened.Add(30 * time.Hour)
	if th.tkey != th.key || w.tkeys[th.tkey] != 1 {
		return
	}
	w.push(at, 2, func(now time.Time) {
		if th.ask != ask || !th.open() || now.Sub(ask.refreshed) < stillWaitingAfter {
			return
		}
		w.s.Checks = append(w.s.Checks, eval.Check{At: now, Name: th.key + " still open, never nagged",
			Expect: map[string]any{"topic_key": th.tkey, "in_still_open": true, "ask_shown_max": 2}})
	})
}

func (w *world) dismiss(th *thread, at time.Time) {
	if !th.open() {
		return
	}
	w.s.Users = append(w.s.Users, UserLine{At: at, Act: ActDismiss, TopicKey: th.tkey})
	th.terminal, th.terminalAt, th.ask = ab.StateDismissed, at, nil
	w.family[th.family]++
}

// --- channels

func (w *world) channel(area string) *channel {
	for _, c := range w.chans {
		if c.area == area {
			return c
		}
	}
	return nil
}

// place puts a new thread into a channel: a learned move first, then its area's accepted channel.
func (w *world) place(th *thread, t time.Time) {
	for i := len(w.moves) - 1; i >= 0; i-- {
		m := w.moves[i]
		if m.kind == th.kind && m.domain == th.domain && m.ch.accepted {
			th.ch, th.placedAt = m.ch, t
			return
		}
	}
	if c := w.channel(th.area); c != nil && c.accepted && th.area != "" {
		th.ch, th.placedAt = c, t
	}
}

// earn proposes a channel when an area has earned one.
func (w *world) earn(t time.Time) {
	if !w.lastProp.IsZero() && t.Sub(w.lastProp) < ab.ChannelEarnEvery || len(w.chans) >= ab.MaxAutoChannels {
		return
	}
	// Resolved threads are history in their area and count too (as in the
	// engine); the question needs one open thread to sit on.
	count, open := map[string]int{}, map[string]bool{}
	for _, th := range w.order {
		live := th.open() || th.terminal == ab.StateResolved
		if live && th.ch == nil && th.area != "" && !th.quieted && t.Sub(th.created) <= ab.ChannelEarnWindow {
			count[th.area]++
			open[th.area] = open[th.area] || th.open()
		}
	}
	areas := make([]string, 0, len(count))
	for a := range count {
		areas = append(areas, a)
	}
	sort.Strings(areas)
	for _, a := range areas {
		if count[a] < ab.ChannelEarnAfter || !open[a] || w.declined[a] || w.channel(a) != nil {
			continue
		}
		c := &channel{area: a, name: a, proposedAt: t}
		w.chans = append(w.chans, c)
		w.lastProp = t
		w.s.Checks = append(w.s.Checks, eval.Check{At: t.Add(5 * time.Minute), Name: "#" + a + " proposed",
			Expect: map[string]any{"collections": []string{a}}})
		w.answerProposal(c, t)
		return
	}
}

func (w *world) answerProposal(c *channel, t time.Time) {
	switch w.pol.Channel {
	case channelAccept:
		w.push(w.awake(t.Add(w.pol.ChannelAfter)), 1, func(at time.Time) {
			w.s.Users = append(w.s.Users, UserLine{At: at, Act: ActAnswerAsk, AskKind: AskChannelCreate, Value: "yes", Channel: c.name})
			c.accepted = true
			for _, th := range w.order {
				if (th.open() || th.terminal == ab.StateResolved) && th.ch == nil && th.area == c.area {
					th.ch, th.placedAt = c, at
				}
			}
			if w.pol.Rename && !w.renamed {
				w.renamed = true
				w.push(w.awake(at.Add(24*time.Hour)), 1, func(at time.Time) { w.rename(c, at) })
			}
			if w.pol.Move && !w.moved {
				w.moved = true
				w.push(w.awake(at.Add(24*time.Hour)), 1, func(at time.Time) { w.move(c, at) })
			}
		})
	case channelDecline:
		w.push(w.awake(t.Add(w.pol.ChannelAfter)), 1, func(at time.Time) {
			w.s.Users = append(w.s.Users, UserLine{At: at, Act: ActAnswerAsk, AskKind: AskChannelCreate, Value: "Not now", Channel: c.name})
			w.declined[c.area] = true
			for i, x := range w.chans {
				if x == c {
					w.chans = append(w.chans[:i], w.chans[i+1:]...)
					break
				}
			}
		})
	}
}

// renames is the person's word for an area's channel.
var renames = map[string]string{"money": "finance", "hiring": "recruiting", "travel": "flights", "customers": "clients", "home": "house",
	"health": "wellness", "learning": "school", "legal": "contracts", "events": "calendar", "code": "ops", "people": "family", "news": "reading"}

func (w *world) rename(c *channel, at time.Time) {
	nn := renames[c.area]
	if nn == "" || !c.accepted {
		return
	}
	w.s.Users = append(w.s.Users, UserLine{At: at, Act: ActRenameChannel, Channel: c.name, Value: nn})
	c.name = nn
}

// move puts the first open, unplaced thread of another area into c; the
// person's move is learned for that kind and sender domain.
func (w *world) move(c *channel, at time.Time) {
	for _, th := range w.order {
		if th.open() && th.ch == nil && th.area != c.area && th.family == "" && !th.quieted && th.tkey == th.key {
			w.s.Users = append(w.s.Users, UserLine{At: at, Act: ActMoveThread, TopicKey: th.tkey, Value: c.name})
			th.ch, th.placedAt = c, at
			w.moves = append(w.moves, move{kind: th.kind, domain: th.domain, ch: c})
			return
		}
	}
}

// --- oracles

func stateWant(st ab.TopicState) string {
	if st == ab.StateActive || st == ab.StateScheduled {
		return "active|scheduled"
	}
	return string(st)
}

func (w *world) checkpoint(t time.Time, name string, daily bool, tr *eval.Trait) {
	w.earn(t)
	since := w.prevDay
	o := eval.Oracle{At: t, Name: name, NeedsYou: []string{}, Moving: []string{}, MustNotShow: []string{}, PingOK: []string{},
		Channels: []string{}, Threads: map[string]eval.OracleThread{}, Trait: tr}
	var still []string
	dots := map[string]string{}
	place := map[string]string{}
	for _, th := range w.order {
		st := th.state(t)
		switch {
		case th.quieted && th.open():
			o.MustNotShow = append(o.MustNotShow, th.key)
			continue
		case st == ab.StateWaitingYou && t.Sub(th.ask.refreshed) < stillWaitingAfter:
			o.NeedsYou = append(o.NeedsYou, th.key)
			dots[th.key] = "gold"
			// red: the deadline is still ahead and at most 2 h away
			// (AFI-ARCHITECTURE §1); a passed deadline is not urgent.
			if d := th.ask.deadline; d != nil && !d.Before(t) && d.Sub(t) <= 2*time.Hour {
				dots[th.key] = "red"
			}
		case st == ab.StateWaitingYou:
			still = append(still, th.key)
		case th.open() && th.lastChange.After(since):
			o.Moving = append(o.Moving, th.key)
		case (st == ab.StateExpired || st == ab.StateDismissed) && t.Sub(th.terminalAt) < foldWindow:
			o.MustNotShow = append(o.MustNotShow, th.key)
		case st == ab.StateResolved && th.expires != nil && !th.expires.After(t) && t.Sub(*th.expires) < foldWindow:
			o.MustNotShow = append(o.MustNotShow, th.key) // settled and past its end: forgotten
		}
		if th.open() && th.ch != nil && th.placedAt.After(since) {
			place[th.key] = th.ch.name
		}
		recent := t.Sub(th.lastChange) < recentWindow || !th.terminalAt.IsZero() && t.Sub(th.terminalAt) < recentWindow
		if recent || st == ab.StateWaitingYou && !th.quieted {
			ot := eval.OracleThread{State: stateWant(st), Follows: th.follows}
			for slot := range th.superseded {
				hist := th.slots[slot]
				cur := hist[len(hist)-1]
				if ot.Slots == nil {
					ot.Slots, ot.Superseded = map[string]string{}, map[string][]string{}
				}
				ot.Slots[slot] = cur.show
				for _, h := range hist[1:] {
					if h.was != "" && !containsFold(cur.value, h.was) {
						ot.Superseded[slot] = append(ot.Superseded[slot], h.was)
					}
				}
				if len(ot.Superseded[slot]) == 0 {
					delete(ot.Superseded, slot)
				}
			}
			o.Threads[th.key] = ot
		}
	}
	if len(still) > 0 {
		o.StillOpen = still
	}
	for _, h := range w.hidden {
		if !h.at.After(t) && t.Sub(h.at) < foldWindow {
			o.MustNotShow = append(o.MustNotShow, "signal:"+h.id)
		}
	}
	ids := make([]string, 0)
	for id, at := range w.pingAt {
		if at.After(since) && !at.After(t) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	o.PingOK = ids
	for _, c := range w.chans {
		o.Channels = append(o.Channels, c.name)
	}
	sort.Strings(o.Channels)
	if len(dots) > 0 {
		o.Dots = dots
	}
	if len(place) > 0 {
		o.Placement = place
	}
	if daily {
		o.Quiet = !w.changed.After(since) && !since.IsZero()
		w.prevDay = t
	}
	w.s.Oracles = append(w.s.Oracles, o)
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}
