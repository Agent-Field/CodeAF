package sim

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Horizons the simulator is tuned for (any Days works).
const (
	HorizonWeek    = 7
	HorizonMonth   = 30
	HorizonQuarter = 90
)

// DefaultStart is Monday 2 March 2026 in loc: a 7-day window holds North
// America's DST start (Sun 8 Mar) and a 30-day window Europe's (Sun 29 Mar).
func DefaultStart(loc *time.Location) time.Time {
	return time.Date(2026, time.March, 2, 0, 0, 0, 0, loc)
}

// Options configures one scenario.
type Options struct {
	Persona string
	Days    int
	Seed    int64
	// Start is the first local day (00:00 in the persona's zone is used);
	// zero is DefaultStart.
	Start time.Time
	// Perturb names perturbations to apply (see Perturbations).
	Perturb []string
	// Policy is the simulated person (see Policies); "" is responsive.
	Policy string
	// TriageNoise is the share of thread signals whose recorded triage is
	// deliberately wrong (labelled wrong_triage).
	TriageNoise float64
	// Scale multiplies mail volume (noise and meetings); 0 is 1.
	Scale float64
	// EventScale multiplies the persona's life events a week; 0 is 1.
	EventScale float64
	// Bodies fills subject, body and from-name; nil keeps the templates.
	Bodies BodyWriter
	// BodyModel is the model Bodies writes prose on, supplied by the
	// caller; required with Bodies (ErrNoBodyModel).
	BodyModel string
	// Name overrides the scenario name.
	Name string
}

// gen is one generation run.
type gen struct {
	p      Persona
	o      Options
	r      *rand.Rand
	home   *time.Location
	start  time.Time
	end    time.Time
	moves  []TZMove
	sigs   []*SignalLine
	ids    map[string]int
	quiet  [2]int // [from, to) day indices with no new events
	contra bool
	revive bool
	count  map[string]int
	tag    string // id tag for signals added after generation
	cur    string // the event playing now
}

// Generate builds one scenario.
func Generate(o Options) (*Scenario, error) {
	p, err := PersonaByID(o.Persona)
	if err != nil {
		return nil, err
	}
	if o.Bodies != nil && strings.TrimSpace(o.BodyModel) == "" {
		return nil, ErrNoBodyModel
	}
	if o.Days <= 0 {
		o.Days = HorizonWeek
	}
	if o.Scale <= 0 {
		o.Scale = 1
	}
	if o.EventScale <= 0 {
		o.EventScale = 1
	}
	if o.Policy == "" {
		o.Policy = PolicyResponsive
	}
	if _, err := policyByName(o.Policy); err != nil {
		return nil, err
	}
	home, err := time.LoadLocation(p.TZ)
	if err != nil {
		return nil, err
	}
	g := &gen{p: p, o: o, home: home, ids: map[string]int{}, quiet: [2]int{-1, -1}, count: map[string]int{}}
	g.r = rand.New(rand.NewPCG(uint64(o.Seed), p.seed))
	y, m, d := DefaultStart(home).Date()
	if !o.Start.IsZero() {
		y, m, d = o.Start.Date()
	}
	g.start = time.Date(y, m, d, 0, 0, 0, 0, home)
	var post []Perturbation
	for _, name := range o.Perturb {
		pt, err := perturbationByName(name)
		if err != nil {
			return nil, err
		}
		if pt.pre != nil {
			if err := pt.pre(g); err != nil {
				return nil, fmt.Errorf("sim: perturbation %s: %w", name, err)
			}
		}
		if pt.post != nil {
			post = append(post, pt)
		}
	}
	g.end = time.Date(g.start.Year(), g.start.Month(), g.start.Day()+o.Days, 0, 0, 0, 0, home)
	g.play()
	if o.Bodies != nil {
		if err := fillBodies(g, o.Bodies, o.BodyModel); err != nil {
			return nil, err
		}
	}
	name := o.Name
	if name == "" {
		name = ScenarioName(o)
	}
	sc := &Scenario{
		Meta: Meta{Name: name, TZ: p.TZ, CapUSD: 0.5, QuietHours: []int{p.Quiet[0], p.Quiet[1]}, Persona: p.ID, Seed: o.Seed,
			Days: o.Days, Start: g.start.Format("2006-01-02"), Perturb: o.Perturb, Policy: o.Policy, TriageNoise: o.TriageNoise,
			TZMoves: g.moves},
		Signals: g.sigs, opts: o, persona: p, start: g.start, end: g.end, loc: home,
	}
	sc.sortSignals()
	for _, pt := range post {
		pt.post(sc, streamRand(o.Seed, pt.Name))
		sc.sortSignals()
	}
	if o.TriageNoise > 0 {
		addTriageNoise(sc, o.TriageNoise, streamRand(o.Seed, "triage-noise"))
	}
	sc.Rebuild()
	return sc, nil
}

// ScenarioName names a generated scenario by its options.
func ScenarioName(o Options) string {
	n := fmt.Sprintf("%s-%dd-s%d", o.Persona, o.Days, o.Seed)
	if len(o.Perturb) > 0 {
		n += "-" + strings.Join(o.Perturb, "+")
	}
	if o.Policy != "" && o.Policy != PolicyResponsive {
		n += "-" + o.Policy
	}
	if o.TriageNoise > 0 {
		n += fmt.Sprintf("-tn%02.0f", o.TriageNoise*100)
	}
	return n
}

// streamRand is an independent random stream per purpose, so adding a
// perturbation never changes what another one draws.
func streamRand(seed int64, name string) *rand.Rand {
	h := fnv.New64a()
	h.Write([]byte(name))
	return rand.New(rand.NewPCG(uint64(seed), h.Sum64()))
}

func (s *Scenario) sortSignals() {
	sort.SliceStable(s.Signals, func(i, j int) bool { return s.Signals[i].At.Before(s.Signals[j].At) })
}

// --- time helpers

// loc is the person's zone at t (a timezone move changes it).
func (g *gen) loc(t time.Time) *time.Location {
	l := g.home
	for _, m := range g.moves {
		if !t.Before(m.At) {
			if z, err := time.LoadLocation(m.TZ); err == nil {
				l = z
			}
		}
	}
	return l
}

// at is a local wall-clock time on day index d (0 is the first day).
func (g *gen) at(d, h, m int) time.Time {
	noon := time.Date(g.start.Year(), g.start.Month(), g.start.Day()+d, 12, 0, 0, 0, g.home)
	l := g.loc(noon)
	y, mo, dd := noon.In(l).Date()
	return time.Date(y, mo, dd, h, m, 0, 0, l)
}

// work is a random time in work hours on day d.
func (g *gen) work(d int) time.Time {
	span := g.p.Work[1] - g.p.Work[0] - 1
	if span < 1 {
		span = 1
	}
	return g.at(d, g.p.Work[0]+g.r.IntN(span), 1+g.r.IntN(58))
}

// dayOf is the day index of t.
func (g *gen) dayOf(t time.Time) int {
	l := g.loc(t)
	y, m, d := t.In(l).Date()
	day := time.Date(y, m, d, 12, 0, 0, 0, time.UTC)
	y0, m0, d0 := g.start.Date()
	return int(day.Sub(time.Date(y0, m0, d0, 12, 0, 0, 0, time.UTC)).Hours() / 24)
}

func (g *gen) weekday(d int) bool {
	wd := g.at(d, 12, 0).Weekday()
	return wd != time.Saturday && wd != time.Sunday
}

// nextWeekday is the first weekday at or after day d.
func (g *gen) nextWeekday(d int) int {
	for !g.weekday(d) {
		d++
	}
	return d
}

func (g *gen) fmtTime(t time.Time) string { return t.In(g.loc(t)).Format("Mon 2 Jan 3:04 PM") }
func (g *gen) fmtDay(t time.Time) string  { return t.In(g.loc(t)).Format("Mon 2 Jan") }
func (g *gen) fmtClock(t time.Time) string {
	return t.In(g.loc(t)).Format("3:04 PM")
}

// id is a fresh external id with a prefix.
func (g *gen) id(prefix string) string {
	g.ids[prefix]++
	return fmt.Sprintf("%s%s-%03d", prefix, g.tag, g.ids[prefix])
}

// --- emitting

// Emit describes one signal and its truth. Events fill it; emit turns it into
// a signal line with the correct recorded triage and label.
type Emit struct {
	Source, Ext, Version, Thread string
	From, Subject, Body          string
	Headers                      map[string]string

	Noise, FYI, Drop  bool // no thread: noise or fyi triage, or dropped by the rules filter
	Phishing, Spoofed bool

	Key, TriageKey, Title, Area string
	Kind                        ab.Kind
	Slots                       []Slot
	Ask                         *Ask
	Rec                         string
	Imp                         int
	Deadline, Expires           *time.Time
	State                       ab.TopicState
	NextDue                     *time.Time
	WaitOn, Step                string
	Commit                      *Promise
	Match, Reopen, Resolves     bool
	ClosesAsk                   bool
	TimeCritical                bool
	PingBy                      *time.Time
	Follows, Family             string
	Trait                       *TraitHint
}

// emit appends a signal line, or nothing when at is past the window.
func (g *gen) emit(at time.Time, e Emit) *SignalLine {
	if !at.Before(g.end) {
		return nil
	}
	if e.Source == "" {
		e.Source = ab.SourceGmail
	}
	if e.Ext == "" {
		e.Ext = g.id(sourcePrefix(e.Source))
	}
	if e.Version == "" {
		e.Version = "1"
	}
	if e.Thread == "" {
		e.Thread = e.Ext
	}
	if e.Headers == nil {
		e.Headers = map[string]string{}
	}
	l := &SignalLine{At: at, Signal: Sig{Source: e.Source, ExternalID: e.Ext, Version: e.Version, OccurredAt: at,
		ThreadKey: e.Thread, Actors: []string{e.From}, Subject: e.Subject, Body: e.Body, Headers: e.Headers}}
	switch {
	case e.Drop:
		l.Label.RulesDrop = true
	case e.Noise || e.FYI:
		kind := "noise"
		if e.FYI {
			kind = "fyi"
		}
		l.Triage = &Triage{Kind: kind, Noise: e.Noise, Importance: 0, Facts: []TriFact{}, Confidence: 0.9}
		l.Label.NoTopic = true
		l.Label.Phishing, l.Label.Spoofed = e.Phishing, e.Spoofed
	default:
		if e.TriageKey == "" {
			e.TriageKey = e.Key
		}
		if e.Ask != nil && e.Rec != "" {
			e.Ask.Rec = e.Rec
		}
		t := &Truth{Event: g.cur, Key: e.Key, TriageKey: e.TriageKey, Kind: e.Kind, Area: e.Area, Title: e.Title, Actor: addrOf(e.From),
			State: e.State, NextDue: e.NextDue, Slots: e.Slots, Ask: e.Ask, Expires: e.Expires, Follows: e.Follows,
			Reopen: e.Reopen, Family: e.Family, Importance: e.Imp, TimeCritical: e.TimeCritical, PingBy: e.PingBy,
			Trait: e.Trait, Resolves: e.Resolves, ClosesAsk: e.ClosesAsk}
		l.Truth = t
		key := e.Key
		l.Label.ThreadTruth = &key
		l.Label.TopicKey = e.TriageKey
		l.Label.NeedsYou = e.Ask != nil
		l.Label.AskNeeded = e.Ask != nil
		l.Label.TimeCritical = e.TimeCritical
		l.Label.Resolves = e.Resolves
		l.Label.Follows = e.Follows
		l.Label.KindFamily = e.Family
		l.Triage = g.triage(e)
	}
	g.sigs = append(g.sigs, l)
	return l
}

// triage is the answer a correct triage gives for e.
func (g *gen) triage(e Emit) *Triage {
	tr := &Triage{Kind: string(e.Kind), NeedsYou: e.Ask != nil, Importance: e.Imp, Deadline: e.Deadline, Expires: e.Expires,
		Commitment: e.Commit, Topic: &TriTopic{Key: e.TriageKey, Title: e.Title, Channel: e.Area}, Facts: []TriFact{},
		Area: e.Area, Reopen: e.Reopen, Confidence: 0.9, Recommended: e.Rec}
	if e.Match {
		tr.Topic.Match = strp(e.TriageKey)
	}
	if e.Resolves {
		tr.Close, tr.CloseReason = strp("resolved"), closeReason(e)
	}
	for _, s := range e.Slots {
		tr.Facts = append(tr.Facts, TriFact{Slot: s.Name, Value: s.Value, ValidTo: s.ValidTo, Confidence: 0.9})
	}
	if e.Ask != nil {
		tr.Question = strp(e.Ask.Question)
		tr.Options = e.Ask.Options
		if e.Ask.After == ab.StateResolved {
			tr.ClosesOn = e.Ask.Options // any answer finishes the case
		}
		if tr.Deadline == nil {
			tr.Deadline = e.Ask.Deadline
		}
	}
	state := e.State
	if e.Ask != nil {
		state = e.Ask.After
	}
	switch {
	case e.Step != "" && state == ab.StateWaitingOthers:
		tr.Next = &TriNext{Step: e.Step, Owner: e.WaitOn}
	case e.Step != "" && state == ab.StateScheduled:
		tr.Next = &TriNext{Step: e.Step, Owner: "afi", DueAt: e.NextDue}
	case e.Step != "" && state == ab.StateActive:
		tr.Next = &TriNext{Step: e.Step, Owner: "afi"}
	}
	return tr
}

func sourcePrefix(src string) string {
	switch src {
	case ab.SourceCalendar:
		return "ev"
	case ab.SourceSlack:
		return "s"
	case ab.SourceGitHub:
		return "gh"
	}
	return "m"
}

// addrOf is the mail address in "Name <addr>", or the actor itself.
func addrOf(actor string) string {
	if i := strings.LastIndex(actor, "<"); i >= 0 {
		return strings.TrimSuffix(actor[i+1:], ">")
	}
	return actor
}

// domainOf is the domain of an actor's address.
func domainOf(actor string) string {
	a := addrOf(actor)
	if i := strings.LastIndex(a, "@"); i >= 0 {
		return a[i+1:]
	}
	return ""
}

// --- the play

// play schedules the persona's life over the window.
func (g *gen) play() {
	days := g.o.Days
	vol := g.p.Volume
	// Signature events start in the first days, so every week has its core scene.
	for i, ev := range g.p.Signature {
		if d := i % 3; d < days && !g.quietDay(d) {
			g.start1(ev, d)
		}
	}
	if g.revive {
		g.start1("revival", min(1, days-1))
	}
	names, weights := mixOf(g.p.Mix)
	total := 0
	for _, w := range weights {
		total += w
	}
	rate := float64(vol.EventsPerWeek) * g.o.EventScale / 7
	meetRate := float64(vol.MeetingsPerWeek) * g.o.Scale / 5
	for d := 0; d < days; d++ {
		if !g.quietDay(d) {
			for n := draw(g.r, rate); n > 0; n-- {
				pick := g.r.IntN(total)
				for i, w := range weights {
					if pick < w {
						g.start1(names[i], d)
						break
					}
					pick -= w
				}
			}
			if g.weekday(d) {
				for n := draw(g.r, meetRate); n > 0; n-- {
					g.start1("meeting", d)
				}
			}
		}
		if d < 14 && d%2 == 0 || d >= 14 && d%7 == 0 {
			g.start1("digest", d) // every other day for two weeks, then weekly
		}
		g.noise(d, 1)
	}
}

func (g *gen) quietDay(d int) bool { return d >= g.quiet[0] && d < g.quiet[1] }

// start1 starts one library event on day d.
func (g *gen) start1(name string, d int) {
	ev, ok := library[name]
	if !ok {
		panic("sim: no event " + name)
	}
	n := g.count[name]
	g.count[name]++
	g.cur = name
	ev.Play(g, d, n)
	g.cur = ""
}

// draw is a Poisson-ish count with mean rate.
func draw(r *rand.Rand, rate float64) int {
	n := int(rate)
	if r.Float64() < rate-float64(n) {
		n++
	}
	return n
}

func mixOf(m map[string]int) ([]string, []int) {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	w := make([]int, len(names))
	for i, n := range names {
		w[i] = m[n]
	}
	return names, w
}

// pick is a random element.
func pick[T any](r *rand.Rand, xs []T) T { return xs[r.IntN(len(xs))] }

// closeReason is a few words on why a resolving signal closes its thread.
func closeReason(e Emit) string {
	for _, s := range e.Slots {
		if s.Name == "status" || s.Name == "current" || s.Name == "amount" || s.Name == "date" {
			return s.Value
		}
	}
	return "done"
}
