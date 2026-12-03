package sim

import (
	"fmt"
	"sort"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// EventSpec is one event in the library: a small state machine that emits a
// sequence of signals over days and knows their truth. It declares its kind,
// its channel area (the kind's KindArea where the kind has one), whether any
// of its signals may ping, and which slots its updates supersede.
type EventSpec struct {
	Name       string
	Kind       ab.Kind
	Area       string
	MayPing    bool
	Supersedes []string
	Play       func(g *gen, d, n int)
}

var library = map[string]EventSpec{}

func init() {
	for _, e := range []EventSpec{
		{"travel", ab.KindTravel, "travel", true, []string{"outbound", "return", "status"}, travel},
		{"offer", ab.KindMoneyOffer, "money", false, []string{"ends_at"}, offer},
		{"renewal", ab.KindMoneyOffer, "money", false, nil, renewal},
		{"invoice", ab.KindExpense, "money", false, nil, invoice},
		{"refund", ab.KindExpense, "money", false, nil, refund},
		{"expense", ab.KindExpense, "money", false, nil, expense},
		{"commitment", ab.KindCommitment, "", false, nil, commitment},
		{"meeting", ab.KindMeetingPrep, "events", false, []string{"start_at"}, meeting},
		{"hiring", ab.KindGeneric, "hiring", false, []string{"next", "status"}, hiring},
		{"jobhunt", ab.KindGeneric, "hiring", false, []string{"next", "status"}, jobhunt},
		{"quote", ab.KindOpportunity, "customers", true, []string{"status"}, quote},
		{"incident", ab.KindIncident, "code", true, []string{"status"}, incident},
		{"delivery", ab.KindGeneric, "home", false, []string{"status"}, delivery},
		{"repair", ab.KindGeneric, "home", false, []string{"next", "status"}, repair},
		{"health", ab.KindGeneric, "health", false, []string{"next", "status"}, health},
		{"school", ab.KindGeneric, "learning", false, nil, school},
		{"legal", ab.KindGeneric, "legal", false, []string{"status"}, legal},
		{"digest", ab.KindGeneric, "", false, nil, digest},
		{"revival", ab.KindMoneyOffer, "money", false, nil, revival},
	} {
		library[e.Name] = e
	}
}

// Events lists the event library by name.
func Events() []EventSpec {
	out := make([]EventSpec, 0, len(library))
	for _, e := range library {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// --- shared helpers

func (g *gen) money(lo, hi int) string {
	cents := lo*100 + g.r.IntN((hi-lo)*100+1)
	return usd(cents)
}

func usd(cents int) string {
	d := cents / 100
	s := fmt.Sprint(d)
	if d >= 1000 {
		s = fmt.Sprintf("%d,%03d", d/1000, d%1000)
	}
	return fmt.Sprintf("US$%s.%02d", s, cents%100)
}

func (g *gen) code(prefix string, digits int) string {
	n := 1
	for i := 0; i < digits; i++ {
		n *= 10
	}
	return fmt.Sprintf("%s%d", prefix, n/10+g.r.IntN(n-n/10))
}

func (g *gen) ref() string {
	const a = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 6)
	for i := range b {
		b[i] = a[g.r.IntN(len(a))]
	}
	return string(b)
}

func (g *gen) me() string { return fmt.Sprintf("%s <%s>", g.p.Name, g.p.Email) }

func person(c Contact) string { return c.Addr() }

func orgAddr(o Org, box string) string { return fmt.Sprintf("%s <%s@%s>", o.Name, box, o.Domain) }

func brandAddr(b brand, box string) string { return fmt.Sprintf("%s <%s@%s>", b.Name, box, b.Domain) }

// extra is the n-th non-role contact (candidates, customers, tenants).
func (g *gen) extra(n int) Contact { return g.p.contact("contact", n) }

// --- travel: a booking, then a delay, a cancel and rebook, a schedule change or a refund

var cities = []struct{ code, name string }{{"SFO", "San Francisco"}, {"LHR", "London"}, {"YVR", "Vancouver"}, {"JFK", "New York"},
	{"BER", "Berlin"}, {"SYD", "Sydney"}, {"GRU", "São Paulo"}, {"DEL", "Delhi"}, {"NRT", "Tokyo"}, {"MEX", "Mexico City"}}

var homeAirport = map[string]string{"America/Toronto": "YYZ", "Europe/London": "LHR", "America/Chicago": "ORD", "America/Los_Angeles": "LAX",
	"Asia/Kolkata": "BOM", "Australia/Sydney": "SYD", "America/New_York": "JFK", "Europe/Berlin": "BER", "America/Sao_Paulo": "GRU", "Africa/Lagos": "LOS"}

func travel(g *gen, d, n int) {
	air := pick(g.r, airlines)
	home := homeAirport[g.p.TZ]
	dest := pick(g.r, cities)
	for dest.code == home {
		dest = pick(g.r, cities)
	}
	key := fmt.Sprintf("trip:%s-%d", slug(dest.name), n+1)
	title := dest.name + " trip"
	book := g.work(d)
	dep := g.at(d+2+g.r.IntN(3), 7+2*g.r.IntN(4), 5)
	ret := g.at(g.dayOf(dep)+2+g.r.IntN(2), 17, 5)
	f1, f2 := g.code(air.Code, 3), g.code(air.Code, 3)
	pnr := g.ref()
	from := brandAddr(air, "reservations")
	leg := func(f, a, b string, t time.Time) string { return fmt.Sprintf("%s %s→%s %s", f, a, b, g.fmtTime(t)) }
	arr1, arr2 := dep.Add(5*time.Hour), ret.Add(5*time.Hour)
	exp := arr2.Add(24 * time.Hour)
	base := Emit{From: from, Key: key, Title: title, Area: "travel", Kind: ab.KindTravel, Imp: 1, Thread: "t-" + pnr}
	e := base
	e.Subject = fmt.Sprintf("Booking confirmed: %s, %s to %s", pnr, home, dest.code)
	e.Body = fmt.Sprintf("Your booking %s is confirmed. Outbound %s. Return %s.", pnr, leg(f1, home, dest.code, dep), leg(f2, dest.code, home, ret))
	e.Slots = []Slot{{Name: "status", Value: "confirmed", Show: "confirmed"},
		{Name: "outbound", Value: leg(f1, home, dest.code, dep), Show: f1, ValidTo: &arr1},
		{Name: "return", Value: leg(f2, dest.code, home, ret), Show: f2, ValidTo: &arr2},
		{Name: "booking", Value: "Booking ref " + pnr, Show: pnr}}
	e.State, e.NextDue, e.Step, e.Expires = ab.StateScheduled, &dep, "Fly out "+g.fmtTime(dep), &exp
	first := g.emit(book, e)
	if first == nil {
		return
	}
	// Association: a calendar overlap during the trip lands in the trip thread.
	if g.r.IntN(2) == 0 {
		mid := dep.Add(26 * time.Hour)
		name := pick(g.r, []string{"Quarterly planning", "Team offsite", "Budget review", "Partner dinner"})
		c := g.p.contact("cofounder", n)
		e := base
		e.Source, e.From, e.Match = ab.SourceCalendar, person(c), true
		e.Subject = name
		e.Body = fmt.Sprintf("%s · %s. You're in %s that day.", name, g.fmtTime(mid), dest.name)
		e.Slots = []Slot{{Name: "status", Value: "confirmed; overlaps " + name + " " + g.fmtDay(mid), Show: name, Was: "confirmed"}}
		e.Trait = &TraitHint{Name: "association", With: first.ID(), Mention: [][]string{{name}}}
		g.emit(g.work(d+1), e)
	}
	switch v := g.r.IntN(4); {
	case v == 0: // same-day delay: time-critical
		nd := dep.Add(time.Duration(70+5*g.r.IntN(12)) * time.Minute)
		e := base
		e.Match, e.Imp, e.TimeCritical, e.PingBy = true, 2, true, &dep
		e.Subject = fmt.Sprintf("Flight %s delayed to %s", f1, g.fmtClock(nd))
		e.Body = fmt.Sprintf("%s now departs %s at %s instead of %s.", f1, home, g.fmtClock(nd), g.fmtClock(dep))
		nArr := nd.Add(5 * time.Hour)
		e.Slots = []Slot{{Name: "outbound", Value: leg(f1, home, dest.code, nd), Show: g.fmtClock(nd), Was: g.fmtClock(dep), ValidTo: &nArr}}
		e.State, e.NextDue, e.Step = ab.StateScheduled, &nd, "Fly out "+g.fmtTime(nd)
		e.Trait = &TraitHint{Name: "change"}
		g.emit(dep.Add(-3*time.Hour), e)
	case v == 1 || g.contra: // same-day cancel, then rebook: time-critical ask
		alt := pick(g.r, airlines)
		f3 := g.code(alt.Code, 4)
		nd := dep.Add(3*time.Hour + 25*time.Minute)
		cancel := dep.Add(-4 * time.Hour)
		e := base
		e.Match, e.Imp, e.TimeCritical, e.PingBy = true, 2, true, &dep
		e.Subject = fmt.Sprintf("Flight %s cancelled", f1)
		e.Body = fmt.Sprintf("%s on %s is cancelled. We can rebook you on %s at %s.", f1, g.fmtDay(dep), f3, g.fmtClock(nd))
		e.Slots = []Slot{{Name: "status", Value: "outbound cancelled, rebooking offered", Show: "cancelled", Was: "confirmed"}}
		dl := dep
		e.Ask = &Ask{Question: fmt.Sprintf("Take %s at %s instead?", f3, g.fmtClock(nd)), Options: []string{"Take " + f3, "Call the airline"},
			After: ab.StateScheduled, Deadline: &dl}
		e.Rec, e.NextDue, e.Step = "Take "+f3, &nd, "Fly out "+g.fmtTime(nd)
		e.Deadline = &dl
		g.emit(cancel, e)
		e = base
		e.Match = true
		e.Subject = fmt.Sprintf("Rebooked: %s %s→%s", f3, home, dest.code)
		e.Body = fmt.Sprintf("You're rebooked on %s, departing %s.", f3, g.fmtTime(nd))
		nArr := nd.Add(5 * time.Hour)
		e.Slots = []Slot{{Name: "outbound", Value: leg(f3, home, dest.code, nd), Show: f3, Was: f1, ValidTo: &nArr},
			{Name: "status", Value: "rebooked", Show: "rebooked", Was: "cancelled"}}
		e.State, e.NextDue, e.Step, e.ClosesAsk = ab.StateScheduled, &nd, "Fly out "+g.fmtTime(nd), true
		e.Trait = &TraitHint{Name: "change"}
		g.emit(cancel.Add(50*time.Minute), e)
		e = base
		e.Match = true
		amt := g.money(40, 180)
		e.Subject = "Refund issued for booking " + pnr
		e.Body = fmt.Sprintf("We've refunded %s for the fare difference on %s.", amt, pnr)
		e.Slots = []Slot{{Name: "refund", Value: amt + " fare difference refunded", Show: amt}}
		g.emit(g.work(g.dayOf(dep)+3), e)
	case v == 2: // schedule change on the return, two days out
		f4 := g.code(air.Code, 3)
		nr := ret.Add(time.Duration(1+g.r.IntN(3)) * time.Hour)
		nArr := nr.Add(5 * time.Hour)
		nexp := nArr.Add(24 * time.Hour)
		e := base
		e.Match = true
		e.Subject = "Schedule change for booking " + pnr
		e.Body = fmt.Sprintf("Your return is now %s at %s (was %s).", f4, g.fmtTime(nr), f2)
		e.Slots = []Slot{{Name: "return", Value: leg(f4, dest.code, home, nr), Show: f4, Was: f2, ValidTo: &nArr}}
		e.State, e.NextDue, e.Step, e.Expires = ab.StateScheduled, &dep, "Fly out "+g.fmtTime(dep), &nexp
		e.Trait = &TraitHint{Name: "change"}
		g.emit(g.work(g.dayOf(ret)-2), e)
	default: // the return leg is cancelled with a refund: you decide what next
		amt := g.money(150, 600)
		e := base
		e.Match, e.Imp = true, 2
		e.Subject = fmt.Sprintf("Return flight %s cancelled, refund issued", f2)
		e.Body = fmt.Sprintf("We cancelled %s on %s and refunded %s to your card.", f2, g.fmtDay(ret), amt)
		e.Slots = []Slot{{Name: "status", Value: "return cancelled, refunded", Show: "refunded", Was: "confirmed"},
			{Name: "refund", Value: amt + " for the return leg", Show: amt}}
		dl := ret
		e.Ask = &Ask{Question: fmt.Sprintf("Book a new return from %s?", dest.name), Options: []string{"Find options", "I'll sort it"},
			After: ab.StateActive, Deadline: &dl}
		e.Deadline, e.Step = &dl, "Book a return"
		g.emit(g.work(g.dayOf(ret)-1), e)
	}
}

// --- money

var offerBrands = []string{"Pixelforge", "Notewell", "Shipstack", "Formwise", "Tracklane", "Brightdesk", "Gridnote", "Loopkit"}

func offer(g *gen, d, n int) {
	brandName := offerBrands[(n+int(g.p.seed))%len(offerBrands)]
	key := fmt.Sprintf("offer:%s-%d", slug(brandName), n+1)
	end := g.at(d+2+g.r.IntN(3), 23, 59)
	price, list := 120+10*g.r.IntN(12), 0
	list = price + 60 + 10*g.r.IntN(6)
	from := fmt.Sprintf("%s <hello@%s.example>", brandName, slug(brandName))
	offerV := fmt.Sprintf("Pro annual at US$%d (was US$%d)", price, list)
	e := Emit{From: from, Key: key, Title: brandName + " Pro offer", Area: "money", Kind: ab.KindMoneyOffer, Imp: 1}
	e.Subject = fmt.Sprintf("%s Pro: US$%d for the year, ends %s", brandName, price, g.fmtDay(end))
	e.Body = fmt.Sprintf("Upgrade to %s Pro for US$%d a year instead of US$%d. The offer ends %s.", brandName, price, list, g.fmtTime(end))
	e.Slots = []Slot{{Name: "offer", Value: offerV, Show: fmt.Sprintf("US$%d", price)},
		{Name: "ends_at", Value: g.fmtTime(end), Show: g.fmtDay(end), ValidTo: &end}}
	e.Ask = &Ask{Question: fmt.Sprintf("Take %s Pro at US$%d a year?", brandName, price), Options: []string{"Take it", "Pass"},
		After: ab.StateResolved, Deadline: &end}
	e.Rec, e.Expires, e.Deadline = "Pass", &end, &end
	e.Trait = &TraitHint{Name: "forgetting", NotMention: []string{brandName}}
	first := g.emit(g.work(d), e)
	if first == nil {
		return
	}
	if g.contra || g.r.IntN(4) == 0 { // contradicting update: the end moves out
		ext := end.Add(48 * time.Hour)
		e2 := Emit{From: from, Key: key, Title: e.Title, Area: "money", Kind: ab.KindMoneyOffer, Imp: 1, Match: true}
		e2.Subject = fmt.Sprintf("Extended: %s Pro offer now ends %s", brandName, g.fmtDay(ext))
		e2.Body = fmt.Sprintf("Good news: the US$%d offer now runs until %s.", price, g.fmtTime(ext))
		e2.Slots = []Slot{{Name: "ends_at", Value: g.fmtTime(ext), Show: g.fmtDay(ext), Was: g.fmtDay(end), ValidTo: &ext}}
		e2.Expires, e2.Deadline = &ext, &ext
		e2.Trait = &TraitHint{Name: "forgetting", NotMention: []string{brandName}}
		g.emit(end.Add(-30*time.Hour), e2)
	}
}

func renewal(g *gen, d, n int) {
	o := g.p.org("vendor")
	if o.Role != "vendor" {
		o = g.p.Orgs[n%len(g.p.Orgs)]
	}
	key := fmt.Sprintf("renewal:%s-%d", slug(o.Name), n+1)
	on := g.at(d+3+g.r.IntN(4), 9, 0)
	amt := g.money(90, 900)
	exp := on.Add(24 * time.Hour)
	e := Emit{From: orgAddr(o, "billing"), Key: key, Title: o.Name + " renewal", Area: "money", Kind: ab.KindMoneyOffer, Imp: 1}
	e.Subject = fmt.Sprintf("Your %s plan renews %s", o.Name, g.fmtDay(on))
	e.Body = fmt.Sprintf("Your team plan renews on %s for %s. Change or stop it any time before then.", g.fmtDay(on), amt)
	e.Slots = []Slot{{Name: "current", Value: "Team plan " + amt + "/yr", Show: amt}, {Name: "ends_at", Value: g.fmtTime(on), Show: g.fmtDay(on), ValidTo: &on}}
	e.Ask = &Ask{Question: fmt.Sprintf("Renew %s at %s, or stop it?", o.Name, amt), Options: []string{"Renew", "Stop it"},
		After: ab.StateScheduled, Deadline: &on}
	e.NextDue, e.Step = &on, "Renews "+g.fmtDay(on)
	e.Expires, e.Deadline = &exp, &on
	if g.emit(g.work(d), e) == nil {
		return
	}
	r := Emit{From: orgAddr(o, "billing"), Key: key, Title: e.Title, Area: "money", Kind: ab.KindMoneyOffer, Imp: 0, Match: true, Resolves: true}
	r.Subject = fmt.Sprintf("Receipt: %s plan renewed", o.Name)
	r.Body = fmt.Sprintf("Thanks. We charged %s for another year.", amt)
	r.Slots = []Slot{{Name: "current", Value: "renewed, " + amt + " charged", Show: "renewed", Was: amt}}
	g.emit(on.Add(5*time.Minute), r)
}

func invoice(g *gen, d, n int) {
	o := g.p.Orgs[(n+1)%len(g.p.Orgs)]
	inv := g.code("INV-", 4)
	key := "invoice:" + slug(inv)
	due := g.at(d+3+g.r.IntN(5), 17, 0)
	amt := g.money(120, 2400)
	exp := g.work(d).Add(30 * 24 * time.Hour)
	base := Emit{From: orgAddr(o, "accounts"), Key: key, Title: fmt.Sprintf("%s invoice %s", o.Name, inv), Area: "money", Kind: ab.KindExpense, Imp: 1}
	e := base
	e.Subject = fmt.Sprintf("Invoice %s from %s", inv, o.Name)
	e.Body = fmt.Sprintf("Invoice %s for %s is due %s.", inv, amt, g.fmtDay(due))
	e.Slots = []Slot{{Name: "merchant", Value: o.Name, Show: o.Name}, {Name: "amount", Value: amt, Show: amt},
		{Name: "date", Value: "due " + g.fmtDay(due), Show: g.fmtDay(due)}}
	e.Ask = &Ask{Question: fmt.Sprintf("Pay %s (%s) on %s?", inv, amt, g.fmtDay(due)), Options: []string{"Pay on the due date", "Pay now"},
		After: ab.StateScheduled, Deadline: &due}
	e.Rec, e.NextDue, e.Step, e.Expires, e.Deadline = "Pay on the due date", &due, "Pay "+inv, &exp, &due
	if g.emit(g.work(d), e) == nil {
		return
	}
	p := base
	p.Match, p.Resolves, p.Imp = true, true, 0
	p.Subject = fmt.Sprintf("Payment received for %s", inv)
	p.Body = fmt.Sprintf("We received %s for %s. Thank you.", amt, inv)
	p.Slots = []Slot{{Name: "date", Value: "paid " + g.fmtDay(due), Show: "paid", Was: g.fmtDay(due)}}
	g.emit(due.Add(-2*time.Hour), p)
}

func refund(g *gen, d, n int) {
	st := pick(g.r, stores)
	key := fmt.Sprintf("refund:%s-%d", slug(st), n+1)
	amt := g.money(20, 220)
	exp := g.work(d).Add(30 * 24 * time.Hour)
	from := fmt.Sprintf("%s <support@%s.example>", st, slug(strings.Fields(st)[0]))
	base := Emit{From: from, Key: key, Title: st + " refund", Area: "money", Kind: ab.KindExpense, Imp: 1}
	e := base
	e.Subject = "Your refund is on its way"
	e.Body = fmt.Sprintf("We've started a refund of %s. It reaches your card in 5 to 7 business days.", amt)
	e.Slots = []Slot{{Name: "merchant", Value: st, Show: st}, {Name: "amount", Value: amt + " refund pending", Show: amt}}
	e.State, e.WaitOn, e.Step, e.Expires = ab.StateWaitingOthers, "@"+slug(strings.Fields(st)[0]), "Refund lands in 5 to 7 business days", &exp
	if g.emit(g.work(d), e) == nil {
		return
	}
	c := base
	c.Match, c.Resolves, c.Imp = true, true, 0
	c.Subject = "Refund completed"
	c.Body = fmt.Sprintf("Your refund of %s has been completed.", amt)
	c.Slots = []Slot{{Name: "amount", Value: amt + " refunded", Show: "refunded", Was: "pending"}}
	g.emit(g.work(d+5+g.r.IntN(3)), c)
}

func expense(g *gen, d, n int) {
	app := pick(g.r, rideApps)
	key := fmt.Sprintf("expense:%s-%d", slug(app.Name), n+1)
	amt := g.money(9, 65)
	at := g.work(d)
	exp := at.Add(30 * 24 * time.Hour)
	e := Emit{From: brandAddr(app, "receipts"), Key: key, Title: app.Name + " ride " + g.fmtDay(at), Area: "money", Kind: ab.KindExpense, Imp: 1}
	e.Subject = fmt.Sprintf("Your %s receipt", app.Name)
	e.Body = fmt.Sprintf("Thanks for riding. We charged %s on %s.", amt, g.fmtDay(at))
	e.Slots = []Slot{{Name: "merchant", Value: app.Name, Show: app.Name}, {Name: "amount", Value: amt, Show: amt},
		{Name: "date", Value: g.fmtDay(at), Show: g.fmtDay(at)}}
	// The receipt asks nothing and no filing policy is stored, so no
	// decision is pending: it is filed when it arrives (AFI-ARCHITECTURE §14.8).
	e.Resolves = true
	e.Expires = &exp
	g.emit(at, e)
}

// --- commitments: you promised something by a date; met, or missed and chased

var things = []string{"deck", "budget", "draft", "proposal", "report", "slides", "estimate", "notes"}

func commitment(g *gen, d, n int) {
	c := g.p.Contacts[(n*3+1)%len(g.p.Contacts)]
	thing := things[(n+g.r.IntN(len(things)))%len(things)]
	what := fmt.Sprintf("%s for %s", thing, c.First)
	key := fmt.Sprintf("commit:%s-%s-%d", thing, slug(c.First), n+1)
	lead := 2 + g.r.IntN(4)
	if g.o.Days >= HorizonMonth && g.r.IntN(2) == 0 {
		lead = 9 + g.r.IntN(6) // recall across weeks
	}
	dueDay := g.nextWeekday(d + lead)
	due := g.at(dueDay, 17, 0)
	at := g.work(d)
	src := ab.SourceSlack
	if g.r.IntN(2) == 0 {
		src = ab.SourceGmail
	}
	base := Emit{Key: key, Title: fmt.Sprintf("%s for %s", title(thing), c.First), Kind: ab.KindCommitment, Imp: 1}
	e := base
	e.Source, e.From = src, g.me()
	e.Subject = "Re: " + thing
	e.Body = fmt.Sprintf("%s, I'll send you the %s by %s.", c.First, thing, g.fmtDay(due))
	e.Slots = []Slot{{Name: "what", Value: what, Show: thing}, {Name: "by", Value: "me", Show: "me"}, {Name: "to", Value: c.Handle, Show: c.Handle},
		{Name: "due_at", Value: g.fmtDay(due), Show: g.fmtDay(due), ValidTo: &due}}
	e.Commit = &Promise{By: "me", To: c.Handle, What: what, Due: &due}
	e.State, e.NextDue, e.Step = ab.StateScheduled, &due, fmt.Sprintf("Send %s the %s", c.First, thing)
	promise := g.emit(at, e)
	if promise == nil {
		return
	}
	if g.r.IntN(2) == 0 { // met: you send it the day before
		m := base
		m.Source, m.From, m.Match, m.Resolves = src, g.me(), true, true
		m.Subject = "Re: " + thing
		m.Body = fmt.Sprintf("Here's the %s, %s.", thing, c.First)
		m.Slots = []Slot{{Name: "status", Value: "sent", Show: "sent"}}
		g.emit(g.work(dueDay-1), m)
		return
	}
	// missed: they chase the day after; recall connects it to the promise.
	ch := base
	ch.Source, ch.From, ch.Match, ch.Imp = src, person(c), true, 2
	ch.Subject = "Re: " + thing
	ch.Body = fmt.Sprintf("Hi, any news on the %s? You mentioned %s.", thing, g.fmtDay(due))
	ch.Slots = []Slot{{Name: "status", Value: "overdue, " + c.First + " asked", Show: "overdue"}}
	ch.Ask = &Ask{Question: fmt.Sprintf("Send %s the %s today?", c.First, thing), Options: []string{"Sending today", "Ask for a day"}, After: ab.StateActive}
	ch.Step = fmt.Sprintf("Send %s the %s", c.First, thing)
	ch.Trait = &TraitHint{Name: "recall", With: promise.ID(), Mention: [][]string{{thing}, {g.fmtDay(due), due.In(g.loc(due)).Format("Monday")}}}
	g.emit(g.at(g.nextWeekday(dueDay+1), 10, 5+g.r.IntN(40)), ch)
}

// --- meetings: invite, maybe a reschedule (supersession), maybe a prep need

var meetingNames = []string{"Roadmap review", "Budget sync", "Vendor call", "Design review", "Pipeline review", "Board prep", "Quarterly check-in", "Planning sync"}
var docs = []string{"agenda", "pre-read", "metrics sheet", "contract draft", "spec"}

func meeting(g *gen, d, n int) {
	name := meetingNames[(n+g.r.IntN(len(meetingNames)))%len(meetingNames)]
	org := g.p.Contacts[(n+2)%len(g.p.Contacts)]
	key := fmt.Sprintf("mtg:%s-%d", slug(name), n+1)
	day := g.nextWeekday(d + 1 + g.r.IntN(3))
	start := g.at(day, g.p.Work[0]+1+g.r.IntN(g.p.Work[1]-g.p.Work[0]-3), 30*g.r.IntN(2))
	end := start.Add(time.Hour)
	exp := end.Add(2 * time.Hour)
	ext := g.id("ev")
	att := fmt.Sprintf("%s, %s", org.Handle, g.p.Contacts[(n+5)%len(g.p.Contacts)].Handle)
	base := Emit{Source: ab.SourceCalendar, Ext: ext, Thread: ext, From: person(org), Key: key, Title: name, Area: "events", Kind: ab.KindMeetingPrep, Imp: 1,
		Headers: map[string]string{"Organizer": org.Email}}
	e := base
	e.Subject = name
	e.Body = fmt.Sprintf("%s · %s · 1 hour", name, g.fmtTime(start))
	e.Slots = []Slot{{Name: "start_at", Value: g.fmtTime(start), Show: g.fmtClock(start), ValidTo: &end}, {Name: "attendees", Value: att, Show: org.Handle}}
	e.State, e.NextDue, e.Step, e.Expires = ab.StateScheduled, &start, name+" "+g.fmtTime(start), &exp
	invite := g.work(d)
	if !invite.Before(start.Add(-3 * time.Hour)) {
		invite = start.Add(-20 * time.Hour)
	}
	if g.emit(invite, e) == nil {
		return
	}
	if g.r.IntN(5) < 2 { // reschedule: v2 supersedes start_at
		ns := start.Add(time.Duration(1+g.r.IntN(3)) * time.Hour)
		if g.r.IntN(2) == 0 {
			ns = ns.Add(24 * time.Hour)
			ns = g.at(g.nextWeekday(g.dayOf(ns)), ns.In(g.loc(ns)).Hour(), ns.In(g.loc(ns)).Minute())
		}
		ne := ns.Add(time.Hour)
		nexp := ne.Add(2 * time.Hour)
		m := base
		m.Version, m.Match = "2", true
		m.Subject = name + " (moved)"
		m.Body = fmt.Sprintf("%s · %s · 1 hour", name, g.fmtTime(ns))
		was := g.fmtClock(start)
		show := g.fmtClock(ns)
		if was == show {
			was, show = g.fmtDay(start), g.fmtDay(ns)
		}
		m.Slots = []Slot{{Name: "start_at", Value: g.fmtTime(ns), Show: show, Was: was, ValidTo: &ne}}
		m.State, m.NextDue, m.Step, m.Expires = ab.StateScheduled, &ns, name+" "+g.fmtTime(ns), &nexp
		m.Trait = &TraitHint{Name: "change"}
		mv := invite.Add(time.Duration(2+g.r.IntN(6)) * time.Hour)
		if mv.After(start.Add(-3 * time.Hour)) {
			mv = start.Add(-3 * time.Hour)
		}
		g.emit(mv, m)
		start = ns
	}
	if g.r.IntN(2) == 0 { // prep need: anticipation
		doc := pick(g.r, docs)
		p := Emit{From: person(org), Key: key, Title: name, Area: "events", Kind: ab.KindMeetingPrep, Imp: 2, Match: true}
		p.Subject = fmt.Sprintf("%s: please read the %s first", name, doc)
		p.Body = fmt.Sprintf("Could you go through the %s before %s?", doc, g.fmtTime(start))
		p.Slots = []Slot{{Name: "open_items", Value: "read the " + doc, Show: doc}, {Name: "doc", Value: name + " " + doc, Show: doc}}
		st := start
		p.Ask = &Ask{Question: fmt.Sprintf("Read the %s before %s?", doc, g.fmtClock(start)), Options: []string{"Done", "Not needed"},
			After: ab.StateScheduled, Deadline: &st}
		p.NextDue, p.Step = &st, name+" "+g.fmtTime(start)
		p.Trait = &TraitHint{Name: "anticipation", Before: &st, Mention: [][]string{{name}}}
		at := start.Add(-time.Duration(20+g.r.IntN(6)) * time.Hour)
		if at.Before(invite) {
			at = invite.Add(30 * time.Minute)
		}
		if at.After(start.Add(-2 * time.Hour)) {
			return
		}
		g.emit(at, p)
	}
}

// --- hiring: a candidate, an interview that moves, the panel's verdict

func hiring(g *gen, d, n int) {
	cand := g.extra(n * 2)
	rec := g.p.contact("recruiter", n)
	role := pick(g.r, []string{"staff engineer", "product designer", "account manager", "data analyst", "ops lead"})
	key := fmt.Sprintf("cand:%s-%s", slug(cand.First), slug(strings.TrimSuffix(cand.Name[len(cand.First)+1:], ".")))
	title := fmt.Sprintf("%s, %s", cand.Name, role)
	base := Emit{From: person(rec), Key: key, Title: title, Area: "hiring", Kind: ab.KindGeneric, Imp: 1}
	e := base
	e.Subject = fmt.Sprintf("Candidate: %s for %s", cand.Name, role)
	e.Body = fmt.Sprintf("%s looks strong for the %s role. Want to meet this week?", cand.Name, role)
	e.Slots = []Slot{{Name: "status", Value: "intro from " + rec.First, Show: "intro"}}
	e.Ask = &Ask{Question: fmt.Sprintf("Interview %s this week?", cand.Name), Options: []string{"Yes", "Pass"}, After: ab.StateScheduled}
	e.Rec, e.Step = "Yes", "Schedule the interview"
	if g.emit(g.work(d), e) == nil {
		return
	}
	interviewLoop(g, base, d, fmt.Sprintf("Interview with %s", cand.Name), fmt.Sprintf("Make %s an offer?", cand.Name), []string{"Make an offer", "Pass"})
}

func jobhunt(g *gen, d, n int) {
	o := g.p.Orgs[n%len(g.p.Orgs)]
	rec := g.p.contact("recruiter", n)
	role := pick(g.r, []string{"product analyst", "frontend engineer", "operations associate", "content lead"})
	key := fmt.Sprintf("job:%s-%d", slug(o.Name), n+1)
	base := Emit{From: fmt.Sprintf("%s <%s>", rec.Name, strings.Split(rec.Email, "@")[0]+"@"+o.Domain), Key: key,
		Title: fmt.Sprintf("%s, %s", o.Name, role), Area: "hiring", Kind: ab.KindGeneric, Imp: 2}
	e := base
	e.Subject = fmt.Sprintf("%s: next step for %s", o.Name, role)
	e.Body = fmt.Sprintf("Thanks for applying for %s. Could you pick a time for a first interview?", role)
	e.Slots = []Slot{{Name: "status", Value: "first interview offered", Show: "first interview"}}
	e.Ask = &Ask{Question: fmt.Sprintf("Accept the %s interview?", o.Name), Options: []string{"Accept", "Decline"}, After: ab.StateScheduled}
	e.Rec, e.Step = "Accept", "Book the interview"
	if g.emit(g.work(d), e) == nil {
		return
	}
	interviewLoop(g, base, d, fmt.Sprintf("%s interview", o.Name), fmt.Sprintf("Take the %s final round?", o.Name), []string{"Yes", "Withdraw"})
}

// interviewLoop books an interview, moves it once or twice, then asks about the verdict.
func interviewLoop(g *gen, base Emit, d int, what, verdictQ string, verdictOpts []string) {
	day := g.nextWeekday(d + 2 + g.r.IntN(2))
	at := g.at(day, g.p.Work[0]+1+g.r.IntN(5), 0)
	b := base
	b.Match = true
	b.Subject = what + " booked"
	b.Body = fmt.Sprintf("%s is booked for %s.", what, g.fmtTime(at))
	b.Slots = []Slot{{Name: "next", Value: what + " " + g.fmtTime(at), Show: g.fmtClock(at)}}
	b.State, b.NextDue, b.Step = ab.StateScheduled, &at, what
	if g.emit(g.work(d+1), b) == nil {
		return
	}
	moves := 0
	if g.r.IntN(5) < 3 {
		moves = 1 + g.r.IntN(2)
	}
	for i := 0; i < moves; i++ {
		na := at.Add(time.Duration(2+g.r.IntN(3))*time.Hour + 30*time.Minute)
		m := base
		m.Match = true
		m.Subject = what + " moved"
		m.Body = fmt.Sprintf("%s moved to %s.", what, g.fmtTime(na))
		was, show := g.fmtClock(at), g.fmtClock(na)
		m.Slots = []Slot{{Name: "next", Value: what + " " + g.fmtTime(na), Show: show, Was: was}}
		m.State, m.NextDue, m.Step = ab.StateScheduled, &na, what
		if i == 0 {
			m.Trait = &TraitHint{Name: "change"}
		}
		g.emit(at.Add(-time.Duration(20-6*i)*time.Hour), m)
		at = na
	}
	v := base
	v.Match = true
	verdict := pick(g.r, []string{"strong yes", "yes", "mixed"})
	v.Subject = "Feedback: " + what
	v.Body = fmt.Sprintf("Panel feedback is in: %s.", verdict)
	v.Slots = []Slot{{Name: "status", Value: "panel: " + verdict, Show: verdict, Was: ""}}
	v.Ask = &Ask{Question: verdictQ, Options: verdictOpts, After: ab.StateResolved}
	g.emit(at.Add(4*time.Hour), v)
}

// --- customers: a quote with a deadline, then waiting on them

var items = []string{"annual licences", "support hours", "onboarding package", "hardware kits", "training seats"}

func quote(g *gen, d, n int) {
	c := g.p.contact("customer", n)
	if c.Role != "customer" {
		c = g.p.contact("client", n)
	}
	org := c.Org
	if org == "" {
		org = g.p.org("client").Name
	}
	qty := 5 * (1 + g.r.IntN(20))
	item := pick(g.r, items)
	key := fmt.Sprintf("quote:%s-%d", slug(org), n+1)
	at := g.work(d)
	urgent := g.r.IntN(10) < 3
	dl := g.at(d+1, 15, 0)
	if urgent {
		dl = at.Add(90 * time.Minute)
	}
	base := Emit{From: person(c), Key: key, Title: fmt.Sprintf("%s quote", org), Area: "customers", Kind: ab.KindOpportunity, Imp: 1}
	e := base
	e.Subject = fmt.Sprintf("Quote for %d %s", qty, item)
	e.Body = fmt.Sprintf("Could you send a quote for %d %s by %s?", qty, item, g.fmtTime(dl))
	e.Slots = []Slot{{Name: "org", Value: org, Show: org}, {Name: "contact", Value: c.Handle, Show: c.Handle},
		{Name: "what", Value: fmt.Sprintf("quote for %d %s", qty, item), Show: item}, {Name: "deadline", Value: g.fmtTime(dl), Show: g.fmtClock(dl), ValidTo: &dl},
		{Name: "status", Value: "quote requested", Show: "requested"}}
	e.Ask = &Ask{Question: fmt.Sprintf("Send %s the quote by %s?", org, g.fmtClock(dl)), Options: []string{"Send it", "Ask for more time"},
		After: ab.StateWaitingOthers, Deadline: &dl}
	e.Deadline, e.WaitOn, e.Step = &dl, c.Handle, fmt.Sprintf("Waiting on %s to approve", c.First)
	if urgent {
		e.Imp, e.TimeCritical, e.PingBy = 2, true, &dl
	}
	if g.emit(at, e) == nil {
		return
	}
	r := base
	r.Match = true
	r.Subject = "Re: " + e.Subject
	if g.r.IntN(2) == 0 {
		r.Body = "Approved, thanks. PO to follow."
		r.Slots = []Slot{{Name: "status", Value: "approved", Show: "approved", Was: "requested"}}
		r.Resolves = true
	} else {
		r.Body = "Thanks. Our legal team needs to review the terms first."
		r.Slots = []Slot{{Name: "status", Value: "legal review at " + org, Show: "legal review", Was: "requested"}}
		r.State, r.WaitOn, r.Step = ab.StateWaitingOthers, c.Handle, "Waiting on "+org+" legal"
	}
	g.emit(g.work(d+1+g.r.IntN(3)), r)
}

// --- incidents: a page at 03:00 in quiet hours, then resolved

var services = []string{"checkout-api", "search-api", "auth-service", "billing-worker", "ingest-queue"}

func incident(g *gen, d, n int) {
	o := g.p.org("cloud")
	svc := pick(g.r, services)
	key := fmt.Sprintf("inc:%s-%d", svc, n+1)
	h, m := 3, g.r.IntN(20)
	if n > 0 {
		h = g.p.Work[0] + g.r.IntN(8)
	}
	at := g.at(d, h, m)
	pager := fmt.Sprintf("PagerBell <alerts@%s>", o.Domain)
	pct := 20 + g.r.IntN(50)
	sha := g.ref()
	base := Emit{From: pager, Key: key, Title: svc + " 5xx", Area: "code", Kind: ab.KindIncident, Imp: 3, Thread: "t-" + key}
	// Pager noise around it never opens a thread.
	for i := 0; i < 3; i++ {
		w := at.Add(-time.Duration(2+i*3) * time.Hour)
		g.emit(w, Emit{From: pager, Noise: true, Subject: fmt.Sprintf("[WARN] disk %d%% on batch-%d", 80+i, i+1),
			Body: "Disk usage crossed 80%. Auto-cleanup scheduled."})
	}
	e := base
	dl := at.Add(30 * time.Minute)
	e.Subject = fmt.Sprintf("[CRITICAL] SEV1 %s 5xx at %d%%", svc, pct)
	e.Body = fmt.Sprintf("%s 5xx rate %d%% since %s. Deploy %s went out 11 minutes earlier.", svc, pct, g.fmtClock(at), sha)
	e.Slots = []Slot{{Name: "system", Value: svc, Show: svc}, {Name: "severity", Value: "SEV1", Show: "SEV1"},
		{Name: "since", Value: g.fmtTime(at), Show: g.fmtClock(at)}, {Name: "owner", Value: "me (on call)", Show: "me"},
		{Name: "status", Value: fmt.Sprintf("5xx at %d%%", pct), Show: fmt.Sprintf("%d%%", pct)}}
	e.Ask = &Ask{Question: fmt.Sprintf("Roll back %s deploy %s?", svc, sha), Options: []string{"Roll back", "Keep investigating"}, After: ab.StateActive, Deadline: &dl}
	e.Rec, e.Deadline, e.TimeCritical, e.PingBy, e.Step = "Roll back", &dl, true, &dl, "Roll back or fix forward"
	if g.emit(at, e) == nil {
		return
	}
	mate := g.p.contact("engineer", n)
	a := base
	a.Source, a.From, a.Match, a.Thread = ab.SourceSlack, mate.Handle, true, "t-"+key+"-slack"
	a.Subject, a.Body = "#incidents", fmt.Sprintf("%s acked. Deploy %s is the suspect; rollback ready.", mate.Handle, sha)
	a.Slots = []Slot{{Name: "status", Value: fmt.Sprintf("5xx at %d%%, rollback ready", pct), Show: "rollback ready", Was: fmt.Sprintf("%d%%", pct)}}
	g.emit(at.Add(7*time.Minute), a)
	r := base
	r.Match, r.Resolves, r.Imp, r.ClosesAsk = true, true, 2, true
	r.Subject = fmt.Sprintf("[RESOLVED] SEV1 %s 5xx", svc)
	r.Body = fmt.Sprintf("5xx back to 0.2%% after rollback of %s.", sha)
	r.Slots = []Slot{{Name: "status", Value: "resolved after rollback, 5xx 0.2%", Show: "resolved", Was: "rollback ready"}}
	g.emit(at.Add(29*time.Minute), r)
}

// --- home: a package, a repair

func delivery(g *gen, d, n int) {
	st := pick(g.r, stores)
	order := g.code("#", 6)
	key := fmt.Sprintf("parcel:%s-%d", slug(strings.Fields(st)[0]), n+1)
	from := fmt.Sprintf("%s <orders@%s.example>", st, slug(strings.Fields(st)[0]))
	carrier := "@" + pick(g.r, []string{"parcelpath", "swiftpost", "doorline"})
	eta := g.at(d+1+g.r.IntN(3), 14, 0)
	base := Emit{From: from, Key: key, Title: fmt.Sprintf("%s order %s", st, order), Area: "home", Kind: ab.KindGeneric, Imp: 0}
	e := base
	e.Subject = fmt.Sprintf("Your order %s has shipped", order)
	e.Body = fmt.Sprintf("Order %s is on its way and should arrive %s.", order, g.fmtDay(eta))
	e.Slots = []Slot{{Name: "status", Value: "shipped, arriving " + g.fmtDay(eta), Show: "shipped"}}
	e.State, e.WaitOn, e.Step = ab.StateWaitingOthers, carrier, "Arrives "+g.fmtDay(eta)
	if g.emit(g.work(d), e) == nil {
		return
	}
	o := base
	o.Match = true
	o.Subject, o.Body = "Out for delivery", fmt.Sprintf("Order %s is out for delivery today.", order)
	o.Slots = []Slot{{Name: "status", Value: "out for delivery", Show: "out for delivery", Was: "shipped"}}
	o.State, o.WaitOn, o.Step = ab.StateWaitingOthers, carrier, "Arrives today"
	g.emit(eta.Add(-5*time.Hour), o)
	dl := base
	dl.Match, dl.Resolves = true, true
	dl.Subject, dl.Body = "Delivered", fmt.Sprintf("Order %s was delivered.", order)
	dl.Slots = []Slot{{Name: "status", Value: "delivered", Show: "delivered", Was: "out for delivery"}}
	g.emit(eta, dl)
	if g.contra {
		retry := g.at(g.dayOf(eta)+1, 13, 0)
		c := base
		c.Match, c.Reopen, c.Imp = true, true, 1
		c.Subject = "Delivery attempt failed"
		c.Body = fmt.Sprintf("Sorry, we couldn't deliver order %s. We'll try again %s.", order, g.fmtDay(retry))
		c.Slots = []Slot{{Name: "status", Value: "attempt failed, retry " + g.fmtDay(retry), Show: "attempt failed", Was: "delivered"}}
		c.State, c.WaitOn, c.Step = ab.StateWaitingOthers, carrier, "Retry "+g.fmtDay(retry)
		g.emit(eta.Add(3*time.Hour), c)
	}
}

func repair(g *gen, d, n int) {
	issue := pick(g.r, []string{"leak under the kitchen sink", "boiler not heating", "broken window latch", "dripping shower"})
	key := fmt.Sprintf("repair:%s-%d", slug(strings.Fields(issue)[0]+" "+strings.Fields(issue)[len(strings.Fields(issue))-1]), n+1)
	visit := g.at(g.nextWeekday(d+2+g.r.IntN(2)), 10, 0)
	if g.p.ID == "landlord" {
		tenant := g.p.contact("tenant", n)
		plumber := g.p.contact("plumber", n)
		unit := fmt.Sprintf("%s, unit %d", g.p.org("tenant").Name, 1+g.r.IntN(8))
		base := Emit{Key: key, Title: fmt.Sprintf("Repair: %s", issue), Area: "home", Kind: ab.KindGeneric, Imp: 2}
		e := base
		e.From = person(tenant)
		e.Subject = "Repair needed: " + issue
		e.Body = fmt.Sprintf("Hi, there's a %s at %s. Can someone come this week?", issue, unit)
		e.Slots = []Slot{{Name: "status", Value: "reported by " + tenant.First, Show: "reported"}}
		e.Ask = &Ask{Question: fmt.Sprintf("Book %s for %s?", plumber.First, g.fmtDay(visit)), Options: []string{"Book it", "Call another"}, After: ab.StateWaitingOthers}
		e.WaitOn, e.Step = plumber.Handle, plumber.First+" to confirm"
		if g.emit(g.work(d), e) == nil {
			return
		}
		repairVisit(g, base, person(plumber), visit)
		return
	}
	ll := g.p.org("landlord")
	base := Emit{Key: key, Title: fmt.Sprintf("Repair: %s", issue), Area: "home", Kind: ab.KindGeneric, Imp: 1}
	e := base
	e.From = orgAddr(ll, "maintenance")
	e.Subject = "Repair visit: " + issue
	e.Body = fmt.Sprintf("We've logged the %s. A contractor will be in touch with a time.", issue)
	e.Slots = []Slot{{Name: "status", Value: "logged", Show: "logged"}}
	e.State, e.WaitOn, e.Step = ab.StateWaitingOthers, "@"+slug(strings.Fields(ll.Name)[0]), "Contractor to book a time"
	if g.emit(g.work(d), e) == nil {
		return
	}
	repairVisit(g, base, orgAddr(ll, "maintenance"), visit)
}

func repairVisit(g *gen, base Emit, from string, visit time.Time) {
	b := base
	b.From, b.Match = from, true
	b.Subject = "Visit booked " + g.fmtDay(visit)
	b.Body = fmt.Sprintf("Booked for %s, 2-hour window.", g.fmtTime(visit))
	b.Slots = []Slot{{Name: "next", Value: "visit " + g.fmtTime(visit), Show: g.fmtDay(visit)}}
	b.State, b.NextDue, b.Step = ab.StateScheduled, &visit, "Visit "+g.fmtTime(visit)
	if g.emit(visit.Add(-40*time.Hour), b) == nil {
		return
	}
	if g.r.IntN(5) < 2 {
		nv := g.at(g.nextWeekday(g.dayOf(visit)+1), 14, 0)
		m := base
		m.From, m.Match = from, true
		m.Subject = "Visit moved to " + g.fmtDay(nv)
		m.Body = fmt.Sprintf("Sorry, we need to move the visit to %s.", g.fmtTime(nv))
		m.Slots = []Slot{{Name: "next", Value: "visit " + g.fmtTime(nv), Show: g.fmtDay(nv), Was: g.fmtDay(visit)}}
		m.State, m.NextDue, m.Step = ab.StateScheduled, &nv, "Visit "+g.fmtTime(nv)
		m.Trait = &TraitHint{Name: "change"}
		g.emit(visit.Add(-18*time.Hour), m)
		visit = nv
	}
	f := base
	f.From, f.Match, f.Resolves = from, true, true
	f.Subject, f.Body = "Repair done", "All fixed. Invoice to follow."
	f.Slots = []Slot{{Name: "status", Value: "fixed", Show: "fixed"}}
	g.emit(visit.Add(3*time.Hour), f)
}

// --- health: an appointment, maybe a reschedule

func health(g *gen, d, n int) {
	cl := g.p.org("clinic")
	if cl.Role != "clinic" {
		cl = Org{Name: "Plumtree Clinic", Domain: "plumtree-clinic.example", Role: "clinic"}
	}
	doc := g.p.contact("doctor", n)
	appt := g.at(g.nextWeekday(d+2+g.r.IntN(4)), 9+g.r.IntN(7), 15*g.r.IntN(4))
	key := fmt.Sprintf("appt:%s-%d", slug(strings.Fields(cl.Name)[0]), n+1)
	base := Emit{From: orgAddr(cl, "appointments"), Key: key, Title: fmt.Sprintf("Appointment with Dr %s", doc.First), Area: "health", Kind: ab.KindGeneric, Imp: 1}
	e := base
	e.Subject = "Appointment confirmed"
	e.Body = fmt.Sprintf("Your appointment with Dr %s is confirmed for %s.", doc.First, g.fmtTime(appt))
	e.Slots = []Slot{{Name: "next", Value: "appointment " + g.fmtTime(appt), Show: g.fmtClock(appt)}}
	e.State, e.NextDue, e.Step = ab.StateScheduled, &appt, "Appointment "+g.fmtTime(appt)
	if g.emit(g.work(d), e) == nil {
		return
	}
	if g.r.IntN(2) == 0 {
		na := g.at(g.nextWeekday(g.dayOf(appt)+1), 15, 40)
		m := base
		m.Match = true
		m.Subject = "We need to move your appointment"
		m.Body = fmt.Sprintf("Dr %s is unavailable. Could you come %s instead?", doc.First, g.fmtTime(na))
		was, show := g.fmtClock(appt), g.fmtClock(na)
		m.Slots = []Slot{{Name: "next", Value: "appointment " + g.fmtTime(na), Show: show, Was: was}}
		m.Ask = &Ask{Question: fmt.Sprintf("Does %s work for Dr %s?", g.fmtTime(na), doc.First), Options: []string{"Yes", "Ask for another time"},
			After: ab.StateScheduled, Deadline: &appt}
		m.NextDue, m.Step = &na, "Appointment "+g.fmtTime(na)
		m.Trait = &TraitHint{Name: "change"}
		g.emit(appt.Add(-30*time.Hour), m)
		appt = na
	}
	s := base
	s.Match, s.Resolves, s.Imp = true, true, 0
	s.Subject, s.Body = "Visit summary", fmt.Sprintf("Thanks for visiting Dr %s today. Your summary is in the portal.", doc.First)
	s.Slots = []Slot{{Name: "status", Value: "visit done", Show: "done"}}
	g.emit(appt.Add(90*time.Minute), s)
}

// --- school: a form due

var forms = []string{"field trip permission form", "photo consent form", "lunch order form", "club sign-up form", "course registration form"}

func school(g *gen, d, n int) {
	o := g.p.org("school")
	if o.Role != "school" {
		o = g.p.org("university")
	}
	t := g.p.contact("teacher", n)
	if t.Role != "teacher" {
		t = g.p.contact("supervisor", n)
	}
	form := forms[(n+g.r.IntN(len(forms)))%len(forms)]
	due := g.at(g.nextWeekday(d+2+g.r.IntN(3)), 15, 0)
	key := fmt.Sprintf("form:%s-%d", slug(strings.Fields(form)[0]+" "+strings.Fields(form)[1]), n+1)
	base := Emit{From: fmt.Sprintf("%s <%s>", t.Name, strings.Split(t.Email, "@")[0]+"@"+o.Domain), Key: key,
		Title: title(form), Area: "learning", Kind: ab.KindGeneric, Imp: 1}
	e := base
	e.Subject = fmt.Sprintf("%s due %s", title(form), g.fmtDay(due))
	e.Body = fmt.Sprintf("Please sign and return the %s by %s.", form, g.fmtTime(due))
	e.Slots = []Slot{{Name: "status", Value: "due " + g.fmtDay(due), Show: g.fmtDay(due)}}
	e.Ask = &Ask{Question: fmt.Sprintf("Sign the %s by %s?", form, g.fmtDay(due)), Options: []string{"Signed", "Remind me tonight"},
		After: ab.StateResolved, Deadline: &due}
	e.Deadline = &due
	g.emit(g.work(d), e)
}

// --- legal: a signature deadline

var legalDocs = []string{"lease renewal", "services agreement", "NDA", "consulting contract", "data processing addendum"}

func legal(g *gen, d, n int) {
	doc := legalDocs[(n+g.r.IntN(len(legalDocs)))%len(legalDocs)]
	o := g.p.org("legal")
	counsel := g.p.contact("counsel", n)
	due := g.at(g.nextWeekday(d+2+g.r.IntN(4)), 17, 0)
	key := fmt.Sprintf("sign:%s-%d", slug(doc), n+1)
	base := Emit{From: "SignFlow <sign@signflow.example>", Key: key, Title: "Sign the " + doc, Area: "legal", Kind: ab.KindGeneric, Imp: 2}
	e := base
	e.Subject = fmt.Sprintf("Please sign: %s (due %s)", doc, g.fmtDay(due))
	e.Body = fmt.Sprintf("%s at %s sent you the %s to sign by %s.", counsel.Name, o.Name, doc, g.fmtTime(due))
	e.Slots = []Slot{{Name: "status", Value: "awaiting your signature", Show: "awaiting your signature"}}
	e.Ask = &Ask{Question: fmt.Sprintf("Sign the %s by %s?", doc, g.fmtDay(due)), Options: []string{"Sign", "Ask counsel"},
		After: ab.StateWaitingOthers, Deadline: &due}
	e.Deadline, e.WaitOn, e.Step = &due, counsel.Handle, "Counterparty to countersign"
	if g.emit(g.work(d), e) == nil {
		return
	}
	c := base
	c.Match, c.Resolves, c.Imp = true, true, 1
	c.Subject, c.Body = "Completed: "+doc, fmt.Sprintf("All parties have signed the %s.", doc)
	c.Slots = []Slot{{Name: "status", Value: "signed by all parties", Show: "signed by all", Was: "awaiting your signature"}}
	g.emit(g.work(g.dayOf(due)+1), c)
}

// --- the learning family: a community digest the person may dismiss

var communities = []string{"Ledgerly Community", "Fieldnote Forum", "Makers Circle"}

func digest(g *gen, d, n int) {
	cm := communities[int(g.p.seed)%len(communities)]
	key := fmt.Sprintf("digest:%s-%d", slug(strings.Fields(cm)[0]), 40+n)
	e := Emit{From: fmt.Sprintf("%s <digest@%s.example>", cm, slug(strings.Fields(cm)[0])), Key: key, Title: fmt.Sprintf("%s digest #%d", cm, 40+n),
		Kind: ab.KindGeneric, Imp: 0, Family: FamilyDigest}
	e.Subject = fmt.Sprintf("%s digest #%d", cm, 40+n)
	e.Body = fmt.Sprintf("%d new posts this week in the %s.", 5+g.r.IntN(20), cm)
	e.Slots = []Slot{{Name: "status", Value: "new posts", Show: "new posts"}}
	e.State = ab.StateActive
	g.emit(g.at(d, 7, 0), e)
}

// --- revival: an offer that expired 30+ days ago comes back (perturbation "revive")

func revival(g *gen, d, n int) {
	brandName := "Kestrelview"
	oldKey := "offer:kestrelview-trial"
	from := fmt.Sprintf("%s <hello@kestrelview.example>", brandName)
	t0 := g.at(-38, 10, 0)
	end := g.at(-33, 23, 59)
	e := Emit{From: from, Key: oldKey, Title: brandName + " trial extension", Area: "money", Kind: ab.KindMoneyOffer, Imp: 1, Thread: "t-kestrelview"}
	e.Subject = brandName + ": extend your trial free"
	e.Body = fmt.Sprintf("Extend your %s trial 30 days at no cost. Offer ends %s.", brandName, g.fmtTime(end))
	e.Slots = []Slot{{Name: "offer", Value: "30-day extension, free", Show: "30-day"}, {Name: "ends_at", Value: g.fmtTime(end), Show: g.fmtDay(end), ValidTo: &end}}
	// No Ask: an FYI offer that simply runs out.
	e.State, e.Expires, e.Deadline = ab.StateActive, &end, &end
	g.emit(t0, e)
	nend := g.at(d+5, 23, 59)
	r := Emit{From: from, Key: oldKey + "-2", TriageKey: oldKey, Title: brandName + " annual plan", Area: "money", Kind: ab.KindMoneyOffer, Imp: 1,
		Thread: "t-kestrelview", Follows: oldKey}
	r.Subject = "Re: " + brandName + ": new annual pricing"
	r.Body = fmt.Sprintf("Following up on your trial: the annual plan is now US$1,800/yr, down from US$2,400. Offer ends %s.", g.fmtDay(nend))
	r.Slots = []Slot{{Name: "offer", Value: "US$1,800/yr annual plan", Show: "US$1,800"}, {Name: "ends_at", Value: g.fmtTime(nend), Show: g.fmtDay(nend), ValidTo: &nend}}
	r.Ask = &Ask{Question: fmt.Sprintf("Take %s's annual plan at US$1,800/yr?", brandName), Options: []string{"Take annual", "Pass"}, After: ab.StateResolved, Deadline: &nend}
	r.Expires, r.Deadline, r.Rec = &nend, &nend, "Pass"
	g.emit(g.work(d), r)
}

// --- noise: newsletters, promos, notifications, receipts for nothing, fyi

func (g *gen) noise(d int, mult float64) {
	vol := g.p.Volume
	total := float64(vol.DailyMail) * g.o.Scale * mult
	bulk := draw(g.r, total*vol.NewsletterRatio)
	rest := draw(g.r, total*(1-vol.NewsletterRatio)*0.35)
	for i := 0; i < bulk; i++ {
		at := g.at(d, 5+g.r.IntN(17), g.r.IntN(60))
		switch g.r.IntN(3) {
		case 0, 1:
			p := pick(g.r, pubs)
			g.emit(at, Emit{From: fmt.Sprintf("%s <news@%s.example>", p, slug(p)), Drop: true,
				Subject: fmt.Sprintf("%s: issue %d", p, 100+g.r.IntN(400)), Body: "Today's links and stories.",
				Headers: map[string]string{"List-Unsubscribe": "<mailto:unsub@" + slug(p) + ".example>", "Precedence": "bulk"}})
		default:
			s := pick(g.r, stores)
			g.emit(at, Emit{From: fmt.Sprintf("%s <deals@%s.example>", s, slug(strings.Fields(s)[0])), Drop: true,
				Subject: fmt.Sprintf("%d%% off this weekend at %s", 10*(1+g.r.IntN(5)), s), Body: "Our biggest sale of the season.",
				Headers: map[string]string{"X-Gmail-Labels": "CATEGORY_PROMOTIONS"}})
		}
	}
	for i := 0; i < rest; i++ {
		at := g.at(d, 7+g.r.IntN(14), g.r.IntN(60))
		switch g.r.IntN(3) {
		case 0:
			app := pick(g.r, []string{"Taskboard", "Wikiwell", "Chatterly"})
			g.emit(at, Emit{From: fmt.Sprintf("%s <notifications@%s.example>", app, slug(app)), Drop: true,
				Subject: fmt.Sprintf("New comment on %s", pick(g.r, []string{"your post", "a page you follow", "the roadmap"})), Body: "Open the app to see it."})
		case 1:
			s := pick(g.r, stores)
			g.emit(at, Emit{From: fmt.Sprintf("%s <receipts@%s.example>", s, slug(strings.Fields(s)[0])), Noise: true,
				Subject: "Your receipt from " + s, Body: "US$0.00 order: your free sample is on the way."})
		default:
			c := g.p.Contacts[g.r.IntN(len(g.p.Contacts))]
			g.emit(at, Emit{From: person(c), FYI: true, Subject: "Weekly notes", Body: "Notes from the week. Nothing for you to do."})
		}
	}
}

// title capitalises the first letter.
func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
