package session

// READING THE USAGE LEDGER: three questions and one control.
//
// Screen 2c asks three things of the same rows and nothing else: which days,
// which models, and what the money was FOR. Screen 3d says how a person moves
// between them — two arrow axes, `shift+←→` for which window and `shift+↑↓` for
// how coarse — so that no letter is spent on time.
//
// Everything here is a PURE FUNCTION over lines a page already has. Nothing in
// this file opens a file, takes a lock or looks at a clock that was not handed
// to it: the read is [UsageCache.Read]'s and the drawing is the page's, and
// arithmetic that sits between them must be callable on a three-second beat
// without anybody having to think about it.
//
// THE EMPTINESS LAW IS THE PAGE'S TO APPLY, NOT THIS FILE'S, and the split is
// deliberate. [UsageByDay] returns a bucket for every day in the window
// INCLUDING the days nothing was spent, because a sparkline that silently
// dropped its quiet days would draw a fortnight as a week and read as busier
// than the fortnight was. Those zero buckets are honest data; what a page must
// not do is print `$0.00` under them. The two are different rules and this one
// is the reader's half.

import (
	"sort"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/roles"
)

// ── the window ──────────────────────────────────────────────────────────────

// UsageGrain is how coarse a window's buckets are: the `shift+↑↓` axis.
type UsageGrain string

const (
	// GrainDay is the ground rung and the one every window starts on.
	GrainDay UsageGrain = "day"
	// GrainWeek buckets from MONDAY, because a person's working week starts
	// there and a sparkline whose bars each straddle two weeks is a sparkline
	// about nothing.
	GrainWeek UsageGrain = "week"
	// GrainMonth is the coarsest rung. There is deliberately no year: a window
	// of years is a question about a machine older than this program.
	GrainMonth UsageGrain = "month"
)

// UsageWindow is WHICH stretch of time a spend page is showing and HOW COARSE
// its buckets are — the two dimensions screen 3d puts on the two arrow axes.
//
// From and To are both INCLUSIVE and both name a BUCKET rather than an instant:
// they are normalized to the first moment of the bucket they fall in
// ([UsageWindow.Normalized]), so a window is a whole number of days, weeks or
// months and never a fortnight and a half. Every method here answers a
// normalized window, so a page can hold one in a field and press arrows at it
// forever without it drifting off the calendar.
//
// The zero UsageWindow covers nothing and is what a page holds before it has
// decided; [LastDays] is where an ordinary one comes from.
type UsageWindow struct {
	From  time.Time
	To    time.Time
	Grain UsageGrain
}

// LastDays is the window a spend page opens on: the last n days ending today,
// bucketed by day. It is a constructor rather than a literal at the call site
// because "the last fourteen days" has an edge case in it — today counts as one
// of them — and a page that got that wrong would be off by a day forever.
func LastDays(now time.Time, days int) UsageWindow {
	if days < 1 {
		days = 1
	}
	end := usageBucketStart(now, GrainDay)
	return UsageWindow{From: end.AddDate(0, 0, -(days - 1)), To: end, Grain: GrainDay}
}

// Normalized is this window with its grain settled and its ends moved onto
// bucket boundaries. Every other method answers one, so callers rarely need it;
// it is exported because a page building a window from a person's own dates does.
func (w UsageWindow) Normalized() UsageWindow {
	if w.Grain != GrainWeek && w.Grain != GrainMonth {
		w.Grain = GrainDay
	}
	if w.From.IsZero() || w.To.IsZero() {
		return w
	}
	if w.To.Before(w.From) {
		w.From, w.To = w.To, w.From
	}
	w.From = usageBucketStart(w.From, w.Grain)
	w.To = usageBucketStart(w.To, w.Grain)
	return w
}

// Buckets is how many bars this window draws — the count that stays the same
// when the grain changes, which is what makes [UsageWindow.Coarser] a zoom
// rather than a jump to somewhere else.
//
// It is bounded by [usageBucketCap]: a window wider than that is a window
// nobody asked for through the arrows, and counting it out one bucket at a time
// would be a loop with a person's clock in it.
func (w UsageWindow) Buckets() int {
	w = w.Normalized()
	if w.From.IsZero() || w.To.IsZero() {
		return 0
	}
	count := 0
	for at := w.From; !at.After(w.To) && count < usageBucketCap; at = usageBucketNext(at, w.Grain) {
		count++
	}
	return count
}

// usageBucketCap bounds every loop over a window's buckets. A sparkline is a
// few dozen cells wide; four hundred is far past any window an arrow key can
// reach in a sitting, and it is here so that a window built from a bad date can
// never turn a draw into a walk through the calendar.
const usageBucketCap = 400

// Step moves the window by its OWN LENGTH — `shift+→` once is the next
// fortnight, not the next day. Paging is what the arrows on screen 3d do: the
// label between them is the reading and the control at once, so a press has to
// change the reading by a whole one of it.
//
// n is how many windows, and it may be negative. A zero window is unmoved,
// because there is nothing there to move.
func (w UsageWindow) Step(n int) UsageWindow {
	w = w.Normalized()
	span := w.Buckets()
	if span == 0 || n == 0 {
		return w
	}
	w.From = usageBucketAdd(w.From, w.Grain, n*span)
	w.To = usageBucketAdd(w.To, w.Grain, n*span)
	return w
}

// Coarser is `shift+↑`: one rung up, KEEPING THE BUCKET COUNT — a fortnight of
// days becomes a fortnight of weeks, which is what screen 3d's own caption says
// the key does. The window's END is what holds still, because the end is where
// a person is looking; the start walks back to make room.
//
// A window already on months answers itself. There is no year rung
// ([GrainMonth] says why).
func (w UsageWindow) Coarser() UsageWindow { return w.regrain(usageCoarser(w.Normalized().Grain)) }

// Finer is `shift+↓`, the exact inverse of [UsageWindow.Coarser], and a window
// already on days answers itself.
func (w UsageWindow) Finer() UsageWindow { return w.regrain(usageFiner(w.Normalized().Grain)) }

// regrain re-buckets the window at a new grain, holding its end and its bucket
// count. It is one function so that the two keys can never come to disagree
// about what a zoom is: `shift+↑` then `shift+↓` lands on the window it started
// from, up to the rounding the calendar itself imposes.
func (w UsageWindow) regrain(grain UsageGrain) UsageWindow {
	w = w.Normalized()
	if grain == w.Grain || w.From.IsZero() || w.To.IsZero() {
		return w
	}
	span := w.Buckets()
	if span < 1 {
		span = 1
	}
	end := usageBucketStart(w.To, grain)
	return UsageWindow{From: usageBucketAdd(end, grain, -(span - 1)), To: end, Grain: grain}
}

// Holds says whether an instant falls inside this window — the whole of the
// last bucket included, which is the part a caller gets wrong on its own: `To`
// names a bucket's FIRST moment, so a window ending today has to hold this
// afternoon.
func (w UsageWindow) Holds(at time.Time) bool {
	w = w.Normalized()
	if w.From.IsZero() || w.To.IsZero() || at.IsZero() {
		return false
	}
	return !at.Before(w.From) && at.Before(usageBucketNext(w.To, w.Grain))
}

// Label is the window said out loud — "aug 12 – aug 25" — and it is the control
// and the reading at once, drawn between the two arrows.
//
// LOWERCASE MONTH, EN DASH, no year while the window sits inside one. That is
// screen 3d's own spelling, and it is a different question from the one
// internal/tui3's `sinceAt` answers with "2 Jan": that is an AGE falling back to
// a date, and this is the edge of a window somebody is steering. A window that
// straddles new year spells the year on both ends rather than on one, because a
// range with a year at one end reads as a typo.
//
// A window of one bucket is one date and no dash. A zero window is "" — the
// emptiness law, so a page that has not chosen a window yet draws no arrows.
func (w UsageWindow) Label() string {
	w = w.Normalized()
	if w.From.IsZero() || w.To.IsZero() {
		return ""
	}
	if w.From.Equal(w.To) {
		return usageDateWord(w.From, false)
	}
	sameYear := w.From.Year() == w.To.Year()
	return usageDateWord(w.From, !sameYear) + " – " + usageDateWord(w.To, !sameYear)
}

// usageDateWord is one end of a label: "aug 12", or "aug 12 2025" where the year
// has to be said. Lowercased in one place so the two ends cannot differ.
func usageDateWord(at time.Time, withYear bool) string {
	if withYear {
		return strings.ToLower(at.Format("Jan 2 2006"))
	}
	return strings.ToLower(at.Format("Jan 2"))
}

// ── the calendar arithmetic the window rests on ─────────────────────────────

// usageBucketStart is the first LOCAL moment of the bucket an instant falls in.
// Local, throughout: a person's day starts when their day starts, and a ledger
// keyed to UTC would draw their evening onto tomorrow's bar.
func usageBucketStart(at time.Time, grain UsageGrain) time.Time {
	at = at.Local()
	switch grain {
	case GrainWeek:
		// Go's week starts on Sunday and a working week does not, so Monday is
		// found by walking back the offset rather than by trusting Weekday's
		// numbering.
		back := (int(at.Weekday()) + 6) % 7
		day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
		return day.AddDate(0, 0, -back)
	case GrainMonth:
		return time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, at.Location())
	}
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
}

// usageBucketAdd moves n buckets from a bucket's start, and re-anchors: adding
// a month to the 31st lands on a day that may not exist, and AddDate's own
// normalization would silently slide the window into the next month.
func usageBucketAdd(at time.Time, grain UsageGrain, n int) time.Time {
	switch grain {
	case GrainWeek:
		return usageBucketStart(at.AddDate(0, 0, 7*n), grain)
	case GrainMonth:
		return usageBucketStart(time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, at.Location()).AddDate(0, n, 0), grain)
	}
	// A DAY IS NOT TWENTY-FOUR HOURS. AddDate walks the calendar rather than the
	// clock, so a window stepped across a daylight-saving boundary still lands on
	// midnight rather than an hour either side of it.
	return usageBucketStart(at.AddDate(0, 0, n), grain)
}

func usageBucketNext(at time.Time, grain UsageGrain) time.Time {
	return usageBucketAdd(at, grain, 1)
}

func usageCoarser(grain UsageGrain) UsageGrain {
	if grain == GrainDay {
		return GrainWeek
	}
	if grain == GrainWeek {
		return GrainMonth
	}
	return GrainMonth
}

func usageFiner(grain UsageGrain) UsageGrain {
	if grain == GrainMonth {
		return GrainWeek
	}
	if grain == GrainWeek {
		return GrainDay
	}
	return GrainDay
}

// ── which days ──────────────────────────────────────────────────────────────

// DaySpend is one bar of the sparkline: a bucket, and what was spent in it.
//
// It is called a DAY because that is what it is at the grain every window starts
// on and the word a person uses for a bar; at week or month grain the same
// struct is a week or a month and [DaySpend.Label] says which.
type DaySpend struct {
	// At is the bucket's first local moment — its identity, and what a page sorts
	// or seeks on.
	At time.Time
	// Label is the bucket said out loud, in [UsageWindow.Label]'s spelling:
	// "aug 12". A week's label is the Monday it starts on; a month's is its
	// first.
	Label string
	Calls int
	// Tokens is input plus output as one sum, which is the figure every surface
	// in this codebase draws ([TaskIndexEntry.Tokens] states the law).
	Tokens int
	USD    float64
}

// UsageByDay buckets lines into the window's own buckets, in order, WITH THE
// EMPTY ONES PRESENT.
//
// The zero buckets are the point. A fortnight with four quiet days in it is a
// fortnight, and a series that dropped them would draw ten bars where fourteen
// belong — every quiet stretch compressed away and every busy one made to look
// continuous. So a bucket nothing landed in is a bucket with zero in it, and
// what a PAGE does with that zero is the page's business (this file's header
// says why the emptiness law splits here).
//
// Lines outside the window are ignored rather than clamped into its ends: a
// window is a question about a stretch of time, and money from outside it piled
// onto the first bar would be an answer to a different one.
//
// ── WHICH DAY A ROW BELONGS TO ──
//
// THE WRITER'S DAY, ALWAYS — [UsageLine.Day], the local calendar day the process
// that made the call was standing in. It is written into the row for exactly
// this reason ([usageDayLayout] says so): a machine in Toronto records a call at
// 23:30 as August 25, and a reader that re-derived the day from the timestamp
// would charge it to August 26 the moment anybody read the ledger under a
// different TZ — over ssh, in a container, in a test. A day that moves depending
// on who is asking is not a day.
//
// WEEKS AND MONTHS BUCKET BY THAT SAME DAY, parsed as a LOCAL date and taken to
// the Monday or the first of the month around it. Said plainly, because it is a
// real consequence rather than a detail: a viewer in another zone sees the
// WRITER'S days, grouped by the READER'S calendar — which is right, since the
// only thing a week or a month can be here is a set of whole days, and the days
// were settled where the money was spent.
//
// A row with no Day on it — an older ledger, a hand-written line — falls back to
// its timestamp read locally, which is the best that can be said about it.
func UsageByDay(lines []UsageLine, window UsageWindow) []DaySpend {
	window = window.Normalized()
	if window.From.IsZero() || window.To.IsZero() {
		return nil
	}
	// The buckets are laid out FIRST and filled second, which is what makes the
	// quiet ones present without a second pass to find the gaps.
	var series []DaySpend
	at := window.From
	for count := 0; !at.After(window.To) && count < usageBucketCap; count++ {
		series = append(series, DaySpend{At: at, Label: usageDateWord(at, false)})
		at = usageBucketNext(at, window.Grain)
	}
	if len(series) == 0 {
		return nil
	}
	// `at` now names the first bucket PAST the window, which is the exclusive
	// upper bound a line is tested against — including the whole of the last
	// bucket, which a test against To alone would cut off at its first moment.
	end := at
	for _, line := range lines {
		// The row's own day, at its first local moment — so the window test and
		// the bucket search are asking the same question, and both of them are
		// asking it about the day the writer recorded.
		when := UsageLineDay(line)
		if when.Before(window.From) || !when.Before(end) {
			continue
		}
		start := usageBucketStart(when, window.Grain)
		// A binary search would be the same answer at a fraction of the reading;
		// the series is at most [usageBucketCap] long and this runs on a beat,
		// so the plain walk stays.
		for i := range series {
			if series[i].At.Equal(start) {
				series[i].Calls += line.Calls
				series[i].Tokens += line.Input + line.Output
				series[i].USD += line.USD
				break
			}
		}
	}
	return series
}

// UsageLineDay is the first local moment of the day a row belongs to: the day
// the WRITER wrote down, parsed as a local date, and the row's own timestamp
// where it says nothing.
//
// It is one function rather than an expression at each site so that the window
// test and the bucket search in [UsageByDay] cannot come to disagree about which
// day a row is on — which would silently drop a row into no bucket at all.
// It is exported so page-level window filters use that same writer-recorded day.
func UsageLineDay(line UsageLine) time.Time {
	if day := strings.TrimSpace(line.Day); day != "" {
		if at, err := time.ParseInLocation(usageDayLayout, day, time.Local); err == nil {
			return at
		}
	}
	return usageBucketStart(line.At, GrainDay)
}

// UsageTotals is what a whole stretch came to: the header line's three figures.
// It is a function rather than a sum a page writes itself so that the page and
// the bars can never disagree about what "last 14 days · $34.10 · 41.2M tokens"
// is a total of.
func UsageTotals(lines []UsageLine) DaySpend {
	var total DaySpend
	for _, line := range lines {
		total.Calls += line.Calls
		total.Tokens += line.Input + line.Output
		total.USD += line.USD
	}
	return total
}

// SpendToday is what was spent on now's local calendar day, in dollars — the
// figure a daily ceiling is measured against.
//
// THE DAY IS THE WRITER'S, through [UsageLineDay], so this and the day's bar in
// [UsageByDay] are one answer: a figure beside the bar that re-derived the day
// from each row's timestamp would disagree with it for every call made near
// midnight in another zone.
func SpendToday(lines []UsageLine, now time.Time) float64 {
	today := usageBucketStart(now, GrainDay)
	var usd float64
	for _, line := range lines {
		if UsageLineDay(line).Equal(today) {
			usd += line.USD
		}
	}
	return usd
}

// SpendShare is how much of a daily budget usd is, as a fraction: 0.5 is half
// of it. It is 0 when there is no budget — config's 0 is no ceiling at all
// (internal/config's DailyBudgetUSDAt), and a share of no ceiling is nothing
// a surface should draw.
//
// IT IS NOT CAPPED AT ONE. A day over its ceiling is news, and a surface drawing
// a bar clamps it there itself; clamping here would hide the overrun from
// every other reader.
//
// The budget is an ARGUMENT and not read here, so this file stays what its
// header says it is: arithmetic over what a page already has.
func SpendShare(usd, budget float64) float64 {
	if budget <= 0 {
		return 0
	}
	return usd / budget
}

// ── which models ────────────────────────────────────────────────────────────

// ModelSpend is one row of "what ran it": a model, and what it cost.
type ModelSpend struct {
	// Model is the provider's own id, and empty where a line named none. A page
	// makes the pretty name; this is the join key.
	Model string
	// Requested is an id the rows asked for when the provider served them under
	// Model (a floating alias it resolved), and empty when none said. A page
	// that joins against the settings, which carry the asked id, reads it.
	Requested string
	Calls     int
	Tokens    int
	USD       float64
}

// UsageByModel groups by the MODEL, dearest first.
//
// THE MODEL ALONE, AND NOT THE PAIR IT USED TO BE. This grouped by (model, role)
// — the role being the auxiliary word a call gave itself, "title", "taskname" —
// on the argument that a page could then say which slice of a model's bill was
// naming. SCREEN 2c asks a different question and says so in its own caption:
// `by the model, and the role it was bound to`. The role a person can act on is
// the CREW BINDING, which is a fact about the settings and not about a call, so
// the page joins each of these rows against [config.ModelSlots] and this file
// answers one row per model. The per-call word is still on every
// [UsageLine.Role] for anything that wants it.
//
// Ties break on calls, then on the name, so two runs over one ledger draw the
// same table in the same order.
func UsageByModel(lines []UsageLine) []ModelSpend {
	totals := map[string]*ModelSpend{}
	for _, line := range lines {
		id := strings.TrimSpace(line.Model)
		row := totals[id]
		if row == nil {
			row = &ModelSpend{Model: id}
			totals[id] = row
		}
		if row.Requested == "" {
			row.Requested = strings.TrimSpace(line.ModelRequested)
		}
		row.Calls += line.Calls
		row.Tokens += line.Input + line.Output
		row.USD += line.USD
	}
	rows := make([]ModelSpend, 0, len(totals))
	for _, row := range totals {
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool {
		switch {
		case rows[i].USD != rows[j].USD:
			return rows[i].USD > rows[j].USD
		case rows[i].Calls != rows[j].Calls:
			return rows[i].Calls > rows[j].Calls
		}
		return rows[i].Model < rows[j].Model
	})
	return rows
}

// ── what it was for ─────────────────────────────────────────────────────────

// The three things money is ever spent ON, in the words a row shows.
//
// THEY ARE A CLOSED THREE BECAUSE THE LEDGER HOLDS THREE KINDS OF ID. There is
// no fourth kind hiding in the file: a line was made inside a piece of work,
// inside an automation the person agreed to, or inside a conversation they
// were having.
const (
	SubjectTask         = "task"
	SubjectAutomation   = "automation"
	SubjectConversation = "conversation"
)

// SubjectSpend is one row of "what it was for": which thing, and what it cost.
type SubjectSpend struct {
	// Kind is one of [SubjectTask], [SubjectAutomation], [SubjectConversation].
	Kind string
	// ID is the thing's own id — a node's id within its session, an
	// automation's id, or the conversation's 16 hex. It is what a page JOINS on
	// to get a title: this file has no titles and will not invent any, so a page
	// reads the name off the task index, the automations store or the session it
	// is already holding.
	ID string
	// Session is the journal the calls were made under — which for a piece of
	// work is THE NODE'S OWN transcript and not the conversation that asked for
	// it, exactly as [UsageLine.Session] is. It is the same value as ID on a
	// conversation row.
	//
	// It said "the conversation a task's work was journaled under" until issue
	// #168, which was never true of a node and misled nobody only because
	// nothing joins on it: a page holding an ID finds the task index row by that
	// ID alone. The conversation a piece of work belongs to is [UsageLine.Root].
	Session string
	// Root is THE CONVERSATION THE WORK BELONGED TO ([UsageLine.Root]), and it is
	// the half of a task's identity that Session is not.
	//
	// A TASK ID IS NOT UNIQUE AND THE PAIR THAT IDENTIFIES ONE IS (id,
	// conversation) — [TaskIndexEntry.ID] says so, and the index's own
	// [TaskIndexEntry.SessionID] is that conversation. Session here is something
	// else entirely: the ledger writes the task node's OWN journal id into it,
	// so a page joining Session against the index matched nothing on real data
	// and fell back to the id alone — which opens whichever conversation's task
	// `7` the reader happened to walk first.
	//
	// It is empty on a row that is not a task, and on a task line written before
	// this field was read, where the id alone is all there is.
	Root string
	// Workspace is the project the money was spent against, and empty where the
	// line named none.
	Workspace string
	// Label is the row's KIND WORD and nothing more: "task", "automation", "chat"
	// ([UsageSubjectWord], which says why they are that short). It is
	// deliberately not a title — see ID — and it is here so that the three
	// spellings live in one place rather than in each page that draws them.
	Label  string
	Calls  int
	Tokens int
	USD    float64
}

// UsageBySubject groups the lines by what they were spent on, dearest first.
//
// AN AUTOMATION'S RUN IS THE AUTOMATION'S AND NOT A TASK, even where it runs
// with a node's id beside it: a person recognises the thing they agreed to
// months ago long before they recognise the run it made this morning, so the
// automation's id wins wherever a line carries both. A line written by the
// standing orders automations replaced is read the same way, under the id it
// was written with. After that a task id wins over a conversation, for the same
// reason — the work is the thing that was asked for.
//
// AND WORK WITH NO ID OF ITS OWN BELONGS TO THE CONVERSATION IT WAS ROOTED IN.
// A fork's hand, and the check that reads what a node left, are whole agents
// with no row anywhere: a hand keeps no journal at all, so its lines name the
// stand-in `unfiled`, and a check's name its own transcript. Grouped on that
// name they drew a row headed by an id nothing in the product can put a title
// on, beside a conversation row missing exactly that money. [UsageLine.Root]
// says whose the work was, so the row it belongs on is the conversation's own —
// which is also where the fold puts the money in that conversation's books.
//
// Ties break the way [UsageByModel]'s do, so the table is stable.
func UsageBySubject(lines []UsageLine) []SubjectSpend {
	type key struct{ kind, id, session string }
	totals := map[key]*SubjectSpend{}
	for _, line := range lines {
		kind, id := SubjectConversation, strings.TrimSpace(line.Session)
		switch {
		case strings.TrimSpace(line.Automation) != "":
			kind, id = SubjectAutomation, strings.TrimSpace(line.Automation)
		case strings.TrimSpace(line.Standing) != "":
			kind, id = SubjectAutomation, strings.TrimSpace(line.Standing)
		case strings.TrimSpace(line.Task) != "":
			kind, id = SubjectTask, strings.TrimSpace(line.Task)
		case strings.TrimSpace(line.Root) != "":
			id = strings.TrimSpace(line.Root)
		}
		at := key{kind, id, strings.TrimSpace(line.Session)}
		if kind == SubjectConversation {
			// A CONVERSATION ROW'S SESSION IS ITS ID, which is what
			// [SubjectSpend.Session] promises — and it is what merges the work
			// above into the conversation rather than leaving it beside it under
			// the journal it happened to run in.
			at.session = id
		}
		if kind == SubjectAutomation {
			// An automation runs in a new folder every time, so grouping its row
			// by the session it happened in would draw one row per run — which
			// is a log, not an answer to "what was this for".
			at.session = ""
		}
		row := totals[at]
		if row == nil {
			row = &SubjectSpend{
				Kind:      kind,
				ID:        id,
				Session:   at.session,
				Root:      strings.TrimSpace(line.Root),
				Workspace: strings.TrimSpace(line.Workspace),
				Label:     UsageSubjectWord(kind),
			}
			totals[at] = row
		}
		row.Calls += line.Calls
		row.Tokens += line.Input + line.Output
		row.USD += line.USD
	}
	rows := make([]SubjectSpend, 0, len(totals))
	for _, row := range totals {
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool {
		switch {
		case rows[i].USD != rows[j].USD:
			return rows[i].USD > rows[j].USD
		case rows[i].Calls != rows[j].Calls:
			return rows[i].Calls > rows[j].Calls
		case rows[i].Kind != rows[j].Kind:
			return rows[i].Kind < rows[j].Kind
		}
		return rows[i].ID < rows[j].ID
	})
	return rows
}

// UsageSubjectWord is the word a row wears for what money went on, and it is the
// one place those three words are spelled — [TaskKindWord]'s law applied to the
// other axis of a spend row. An unknown kind reads as nothing rather than as
// itself, because a machine word leaking onto a screen is the failure this
// function exists to prevent.
//
// THEY ARE COLUMN WORDS AND SO THEY ARE SHORT. They were `a task` and `a
// conversation`, which are how a SENTENCE names those things and twice what a
// column needs: the spend place stands them in a column of their own beside the
// project and the figure, where the article is a cell spent saying nothing and
// `conversation` is twelve of them. `chat` is what this surface already counts
// them in — the tasks place's own head row says `3 chats · 8 subtasks` — and
// the long spelling stays where it belongs, in prose (home's `start a new
// conversation`).
func UsageSubjectWord(kind string) string {
	switch kind {
	case SubjectTask:
		return "task"
	case SubjectAutomation:
		return "automation"
	case SubjectConversation:
		return "chat"
	}
	return ""
}

// ── one node and everything under it ────────────────────────────────────────

// Receipt is what one node cost, in the three readings every spend surface in
// this program wants — and it is ONE OBJECT, computed in ONE PLACE
// ([UsageTree]), because the alternative is what issue #269 measured: the card,
// the roster and the spend place quoting three different costs for the same
// piece of work, each summing the same rows a slightly different way.
//
// A SURFACE CHOOSES WHAT TO SHOW AND NEVER WHAT TO SUM. The status line's money
// segment and Settings→Spending's `this one` show [Receipt.Folded]; /cost prints
// Direct beside Children under it — readings of one arithmetic, rather than one
// arithmetic per surface.
//
// THE SPLIT IS THE POINT AND THE FOLDED FIGURE IS THE HEADLINE. The defect the
// split answers (issue #145) is a conversation whose ambient figure read $2.53
// while the tasks it had started were spending $51.05 — the smaller number,
// alone, for two hours, because a node's money only reaches the node's own books
// when the child closes. Folded is the honest one; the halves are what makes it
// auditable rather than a figure that jumped.
type Receipt struct {
	// Unbilled is the owned calls whose provider receipts could not be priced.
	Unbilled int

	// Direct is what the node's OWN calls cost — its turns and the auxiliary
	// calls made on its behalf.
	Direct float64
	// Children is every call made inside work this node started, at any depth,
	// including the checks and the repair rounds — and the hands a turn forked,
	// which are the node's own answer being worked on in parallel rather than a
	// task, and are counted here because they are money the node's books do not
	// hold until they come home. It is what those books will eventually hold as
	// each piece of work closes, and it is here now.
	Children float64
	// Calls is the whole subtree's requests, on [Receipt.Folded]'s terms: the
	// denominator the total is the sum over.
	Calls int
	// Input, Output and CacheRead are the whole subtree's token counts on the
	// same terms as [Receipt.Calls], and CacheReads splits CacheRead by the
	// model each ledger row named so cache savings stay priced at the model
	// that served the call.
	Input       int
	Output      int
	CacheRead   int
	EmptyReflex int
	CacheReads  map[string]int
}

// Folded is the whole subtree: the node and the work it started.
func (r Receipt) Folded() float64 { return r.Direct + r.Children }

// UsageTree is the one place a receipt is computed: what a conversation spent
// itself, and what the work it started spent.
//
// IT IS EACH CALL ONCE, which is the whole reason it reads the ledger rather
// than adding a running total of its own. A fold writes no ledger line
// ([Agent.addFoldedUsage]), so a node's calls are here under the node that made
// them whether the node is still running or closed an hour ago — and a reader
// that added this to a conversation's own books would count a closed node
// twice. The books and this are two readings of the same money, not two
// quantities to add.
//
// A LINE BELONGS TO THE WORK WHENEVER IT NAMES A ROOT, and to the conversation
// only when it names the conversation itself. That ordering matters at exactly
// one point: a conversation whose journal id somehow appeared as a root would
// otherwise be counted in both halves.
//
// An empty conversation id matches nothing at all rather than everything, which
// is the honest answer for a surface that does not know which conversation it
// is in.
func UsageTree(lines []UsageLine, conversation string) Receipt {
	var receipt Receipt
	conversation = strings.TrimSpace(conversation)
	if conversation == "" {
		return receipt
	}
	for _, line := range lines {
		switch {
		case strings.TrimSpace(line.Root) == conversation:
			receipt.Children += line.USD
		case strings.TrimSpace(line.Session) == conversation:
			receipt.Direct += line.USD
		default:
			continue
		}
		if line.Unbilled {
			receipt.Unbilled++
		}
		receipt.Calls += line.Calls
		receipt.Input += line.Input
		receipt.Output += line.Output
		receipt.CacheRead += line.CacheRead
		if line.CacheRead > 0 {
			if receipt.CacheReads == nil {
				receipt.CacheReads = make(map[string]int)
			}
			receipt.CacheReads[strings.TrimSpace(line.Model)] += line.CacheRead
		}
		if line.Empty && line.Role == string(roles.RoleReflex) {
			receipt.EmptyReflex += max(line.Calls, 1)
		}
	}
	return receipt
}
