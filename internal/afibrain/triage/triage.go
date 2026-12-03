package triage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	// The built-in kinds must be registered before a prompt names them.
	"github.com/Agent-Field/codeaf/internal/afibrain/kinds"
)

// ErrUnreadable is a model answer that was not one JSON object twice in a row.
var ErrUnreadable = errors.New("afibrain: triage answer could not be read")

// Usage is what one or more model calls cost.
type Usage struct {
	Model     string
	InTokens  int
	OutTokens int
	CostUSD   float64
}

func (u *Usage) add(v Usage) {
	if v.Model != "" {
		u.Model = v.Model
	}
	u.InTokens += v.InTokens
	u.OutTokens += v.OutTokens
	u.CostUSD += v.CostUSD
}

// Completer makes one structured-output model call and returns the raw
// answer and what it cost. Rates is the price of its next call, read before
// the call is made, so spend is priced before it runs. ProviderCompleter is
// a direct one; Cassette replays.
type Completer interface {
	Complete(ctx context.Context, req StructuredRequest) (raw []byte, usage Usage, err error)
	Rates(ctx context.Context) (Rates, error)
}

// RatesOf is c's price for its next call; an error, or rates that do not
// price a call, is ErrUnpriced.
func RatesOf(ctx context.Context, c Completer) (Rates, error) {
	r, err := c.Rates(ctx)
	switch {
	case errors.Is(err, ErrUnpriced):
		return Rates{}, err
	case err != nil:
		return Rates{}, fmt.Errorf("%w (%v)", ErrUnpriced, err)
	case !r.Known():
		return Rates{}, ErrUnpriced
	}
	return r, nil
}

// Promise is a disposed commitment.
type Promise struct {
	By, To, What string
	Due          *time.Time
}

// TopicProposal is the disposed topic: Match is empty unless proven.
type TopicProposal struct {
	Key, Title, Match string
	// Channel is the proposed area, a starter channel name, or "".
	Channel string
}

// Fact is a disposed slot value.
type Fact struct {
	Slot       string
	Value      string
	ValidTo    *time.Time
	Confidence float64
}

// Disposed is the model's proposal after the engine has checked it. Dropped
// holds facts whose slot the kind does not have; Notes says what else was
// cleared (a match, a watch id, a recommendation).
type Disposed struct {
	Kind        ab.Kind
	FYI         bool
	NeedsYou    bool
	Noise       bool
	Importance  ab.Importance
	Deadline    *time.Time
	Expires     *time.Time
	Commitment  *Promise
	Topic       TopicProposal
	Facts       []Fact
	Question    string
	Options     []string
	Recommended string
	// ClosesOn are the Options that finish the case once chosen.
	ClosesOn []string
	WatchIDs []string
	Reopen   bool
	// Next is the thread's next step; its Owner is "me", "afi" or an
	// "@handle", else the whole step is cleared.
	Next ab.Next
	// Close is CloseResolved when the model proposes this signal finishes
	// the thread, else "". The runner disposes it (it never closes a thread
	// that still waits on you).
	Close       string
	CloseReason string
	// Filed is the engine's own close: a record of its kind that asks
	// nothing (kinds.Record). The runner keeps it open when a decision on
	// it is pending.
	Filed      bool
	Confidence float64
	Dropped    []Fact
	Notes      []string
}

// MaxOptions caps an Ask's options; MinOptions is the fewest that make a
// choice.
const (
	MaxOptions = 4
	MinOptions = 2
)

// MatchOverlap is the title/subject token overlap that alone proves a match.
const MatchOverlap = 0.5

// Triage asks the completer's model about one signal and disposes its
// answer. It prices the call first at the completer's rates: when the price
// is unknown it returns ErrUnpriced, and when the budget refuses,
// ErrOverBudget, both without calling the model, and the caller degrades to
// rules-only. An answer that is not JSON is asked for once more, then
// ErrUnreadable.
func Triage(ctx context.Context, c Completer, b Budget, sig ab.Signal, candidates []Candidate, watches []Watch) (Disposed, Usage, error) {
	if len(candidates) > MaxCandidates {
		candidates = candidates[:MaxCandidates] // a match may only name a topic the model saw
	}
	req := BuildRequest(sig, candidates, watches)
	var total Usage
	for attempt := 0; attempt < 2; attempt++ {
		if attempt == 1 {
			req.User += "\nYour last answer was not one valid JSON object. Answer with the JSON object only."
		}
		raw, u, err := call(ctx, c, b, sig.Scope, req)
		total.add(u)
		if err != nil {
			return Disposed{}, total, err
		}
		res, ok := parse(raw)
		if !ok {
			continue
		}
		return Dispose(ab.Default, res, sig, candidates, watches), total, nil
	}
	return Disposed{}, total, ErrUnreadable
}

// call reserves the estimate, calls the model and settles at the actual cost.
// A failed call with no confirmed cost keeps the whole reservation: money may
// have been spent, so the budget assumes it was.
func call(ctx context.Context, c Completer, b Budget, scope ab.Scope, req StructuredRequest) ([]byte, Usage, error) {
	rates, err := RatesOf(ctx, c)
	if err != nil {
		return nil, Usage{}, err
	}
	est, err := rates.Estimate(PromptBound(req), req.MaxTokens)
	if err != nil {
		return nil, Usage{}, err
	}
	release, err := b.Reserve(ctx, scope, est)
	if err != nil {
		return nil, Usage{}, fmt.Errorf("%w (%v)", ErrOverBudget, err)
	}
	raw, u, err := c.Complete(ctx, req)
	switch {
	case err != nil && u.CostUSD <= 0:
		release(est)
	default:
		release(u.CostUSD)
	}
	return raw, u, err
}

// parse reads one JSON object, tolerating a code fence around it.
func parse(raw []byte) (Result, bool) {
	text := strings.TrimSpace(string(raw))
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return Result{}, false
	}
	var r Result
	if err := json.Unmarshal([]byte(text[start:end+1]), &r); err != nil {
		return Result{}, false
	}
	return r, true
}

// Dispose checks a model proposal against the registry, the candidates and
// the watches: unknown kind → generic, slots outside the kind dropped,
// importance and confidence clamped, a match kept only when the candidate
// exists and its key, thread or title agrees, unknown watch ids removed,
// times parsed as RFC3339 or cleared.
func Dispose(reg *ab.Registry, r Result, sig ab.Signal, candidates []Candidate, watches []Watch) Disposed {
	d := Disposed{
		NeedsYou:   r.NeedsYou,
		Noise:      r.Noise,
		Importance: ab.Importance(r.Importance).Clamp(),
		Deadline:   when(r.Deadline),
		Expires:    when(r.Expires),
		Reopen:     r.Reopen,
		Confidence: clamp01(r.Confidence),
		Topic:      TopicProposal{Key: strings.TrimSpace(r.Topic.Key), Title: oneLine(r.Topic.Title)},
	}
	if c := ab.ChannelName(r.Topic.Channel); ab.IsStarter(c) {
		d.Topic.Channel = c
	} else if strings.TrimSpace(r.Topic.Channel) != "" {
		d.Notes = append(d.Notes, fmt.Sprintf("channel %q is not a starter area; cleared", r.Topic.Channel))
	}
	switch kind := ab.Kind(strings.TrimSpace(r.Kind)); {
	case kind == KindNoise:
		d.Kind, d.Noise = ab.KindGeneric, true
	case kind == KindFYI:
		d.Kind, d.FYI = ab.KindGeneric, true
	case reg.Known(kind):
		d.Kind = kind
	default:
		d.Kind = ab.KindGeneric
		if kind != "" {
			d.Notes = append(d.Notes, fmt.Sprintf("kind %q is unknown; generic", kind))
		}
	}
	spec := reg.Kind(d.Kind)
	for _, f := range r.Facts {
		fact := Fact{Slot: strings.TrimSpace(f.Slot), Value: strings.TrimSpace(f.Value), ValidTo: when(f.ValidTo), Confidence: clamp01(f.Confidence)}
		if fact.Value == "" {
			continue
		}
		if !spec.HasSlot(fact.Slot) {
			d.Dropped = append(d.Dropped, fact)
			continue
		}
		d.Facts = append(d.Facts, fact)
	}
	d.Topic.Title = recordTitle(d.Kind, d.Topic.Title, d.Facts)
	if c := r.Commitment; c != nil && strings.TrimSpace(c.What) != "" {
		p := Promise{By: strings.TrimSpace(c.By), To: strings.TrimSpace(c.To), What: strings.TrimSpace(c.What), Due: when(c.Due)}
		if p.By != "" && p.To != "" {
			d.Commitment = &p
		} else {
			// The ledger keeps a promise by someone to someone; half of
			// one is dropped here, never a failed write later.
			d.Notes = append(d.Notes, fmt.Sprintf("commitment %q names no one who owes it or no one it is owed to; dropped", p.What))
		}
	}
	if r.Question != nil {
		d.Question = oneLine(*r.Question)
	}
	for _, o := range r.Options {
		if o = oneLine(o); o != "" && len(d.Options) < MaxOptions {
			d.Options = append(d.Options, o)
		}
	}
	if rec := oneLine(r.Recommended); rec != "" {
		if slices.Contains(d.Options, rec) {
			d.Recommended = rec
		} else {
			d.Notes = append(d.Notes, fmt.Sprintf("recommended %q is not an option; cleared", rec))
		}
	}
	for _, o := range r.ClosesOn {
		if o = oneLine(o); slices.Contains(d.Options, o) && !slices.Contains(d.ClosesOn, o) {
			d.ClosesOn = append(d.ClosesOn, o)
		}
	}
	if r.Topic.Match != nil {
		if id := strings.TrimSpace(*r.Topic.Match); id != "" {
			if why := matchProof(id, d.Topic.Key, sig, candidates); why == "" {
				d.Topic.Match = id
			} else {
				d.Notes = append(d.Notes, fmt.Sprintf("match %s cleared: %s", id, why))
			}
		}
	}
	if r.Next != nil {
		if owner, ok := nextOwner(r.Next.Owner); ok {
			d.Next = ab.Next{Step: oneLine(r.Next.Step), Owner: owner, DueAt: when(r.Next.DueAt)}
		} else if strings.TrimSpace(r.Next.Owner) != "" {
			d.Notes = append(d.Notes, fmt.Sprintf("next owner %q is not me, afi or an @handle; cleared", r.Next.Owner))
		}
	}
	// A choice put to the person (§14.8(c)) keeps a record from being
	// filed, even when the question itself is cleared below.
	choice := d.Question != "" && len(d.Options) >= MinOptions
	if d.Question != "" && !d.NeedsYou {
		d.Notes = append(d.Notes, fmt.Sprintf("question %q came with needs_you false; cleared", d.Question))
		d.DropQuestion()
	}
	if d.Question != "" && len(d.Options) < MinOptions {
		// An Ask is a choice between ready answers. A question with none,
		// or with one, is not one, and the needs_you it came with goes
		// too: the thread's own step, promise and deadline stay, and
		// bring it to Needs you when they fall due.
		why := "has no options"
		if len(d.Options) == 1 {
			why = "has one answer, not a choice"
		}
		d.Notes = append(d.Notes, fmt.Sprintf("question %q %s; cleared", d.Question, why))
		d.DropQuestion()
		if d.NeedsYou {
			d.NeedsYou = false
			d.Notes = append(d.Notes, "needs_you came with that question; cleared")
		}
	}
	if r.Close != nil {
		switch c := strings.ToLower(strings.TrimSpace(*r.Close)); c {
		case CloseResolved:
			d.Close, d.CloseReason = c, oneLine(r.CloseReason)
		case "", "null":
		default:
			d.Notes = append(d.Notes, fmt.Sprintf("close %q is not resolved; cleared", c))
		}
	}
	if d.Close == "" && !choice && finishedRecord(d) {
		d.Close, d.CloseReason, d.Filed = CloseResolved, "a record; nothing asked of anyone", true
		d.Notes = append(d.Notes, "a "+string(d.Kind)+" record that asks nothing is filed")
	}
	known := map[string]bool{}
	for _, w := range watches {
		known[w.ID] = true
	}
	for _, id := range r.WatchIDs {
		switch {
		case known[id] && !slices.Contains(d.WatchIDs, id):
			d.WatchIDs = append(d.WatchIDs, id)
		case !known[id]:
			d.Notes = append(d.Notes, fmt.Sprintf("watch %s is unknown; cleared", id))
		}
	}
	return d
}

// DropQuestion clears the question and everything that belongs to it.
func (d *Disposed) DropQuestion() {
	d.Question, d.Options, d.Recommended, d.ClosesOn = "", nil, "", nil
}

// KeepOpen undoes the engine's own filing (Filed) and notes why.
func (d *Disposed) KeepOpen(why string) {
	if !d.Filed {
		return
	}
	d.Close, d.CloseReason, d.Filed = "", "", false
	d.Notes = append(d.Notes, "kept open: "+why)
}

// finishedRecord is a signal of a kind with record slots (kinds.Record),
// all of them filled, that asks nothing of anyone: no question, no
// needs-you, no next step, no deadline and no promise. It is done the
// moment it arrives, so it is filed, never left waiting.
func finishedRecord(d Disposed) bool {
	slots := kinds.Record(d.Kind)
	if len(slots) == 0 || d.NeedsYou || d.Question != "" || d.Next != (ab.Next{}) || d.Deadline != nil || d.Commitment != nil {
		return false
	}
	has := map[string]bool{}
	for _, f := range d.Facts {
		has[f.Slot] = true
	}
	for _, s := range slots {
		if !has[s] {
			return false
		}
	}
	return true
}

// recordTitle names a record's thing and figure (kinds.Naming) when the
// model's title leaves them out: an empty title becomes "thing figure", a
// title without the figure gains it. Any other title is kept.
func recordTitle(kind ab.Kind, title string, facts []Fact) string {
	thingSlot, figureSlot := kinds.Naming(kind)
	if figureSlot == "" {
		return title
	}
	var thing, figure string
	for _, f := range facts {
		switch f.Slot {
		case thingSlot:
			thing = f.Value
		case figureSlot:
			figure = f.Value
		}
	}
	switch {
	case figure == "" || hasFigure(title, figure):
		return title
	case title != "":
		return title + " " + figure
	case thing != "":
		return thing + " " + figure
	}
	return title
}

// hasFigure says the title already holds the figure's whole part ("€30"
// for "€30.00", "US$1,357" for "US$1,357.35").
func hasFigure(title, figure string) bool {
	whole, _, _ := strings.Cut(strings.ReplaceAll(figure, ",", ""), ".")
	var digits strings.Builder
	for _, r := range whole {
		if unicode.IsDigit(r) {
			digits.WriteRune(r)
		}
	}
	if digits.Len() == 0 {
		return true
	}
	for _, tok := range strings.FieldsFunc(strings.ReplaceAll(title, ",", ""), func(r rune) bool { return !unicode.IsDigit(r) }) {
		if tok == digits.String() {
			return true
		}
	}
	return false
}

// nextOwner normalizes a next step's owner: "me", "afi", or "@handle"
// (letters, digits, '.', '_' and '-'), lowercased, with a name's spaces as '-'.
func nextOwner(raw string) (string, bool) {
	o := strings.ToLower(strings.TrimSpace(raw))
	switch o {
	case ab.OwnerMe, ab.OwnerAfi:
		return o, true
	}
	h, ok := strings.CutPrefix(o, "@")
	// A party named as written ("@Pine Street Dental") is the same handle.
	h = strings.Join(strings.Fields(h), "-")
	o = "@" + h
	if !ok || h == "" || len(h) > 64 {
		return "", false
	}
	for _, c := range h {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '.' && c != '_' && c != '-' {
			return "", false
		}
	}
	return o, true
}

// matchProof returns "" when a proposed match is proven, else why not.
func matchProof(id, key string, sig ab.Signal, candidates []Candidate) string {
	for _, c := range candidates {
		if c.ID != id {
			continue
		}
		if key != "" && c.Key == key {
			return ""
		}
		if sig.ThreadKey != "" && slices.Contains(c.ThreadKeys, sig.ThreadKey) {
			return ""
		}
		if distinctOverlap(c, sig.Subject, candidates) >= MatchOverlap {
			return ""
		}
		return "key, thread and title do not agree"
	}
	return "not an open topic offered"
}

// distinctOverlap is Overlap counted on the words of c's title that no other
// offered candidate's title has: a word every open case shares ("quote")
// tells none of them apart, so it proves no match.
func distinctOverlap(c Candidate, subject string, candidates []Candidate) float64 {
	t, s := words(c.Title), words(subject)
	for _, o := range candidates {
		if o.ID == c.ID {
			continue
		}
		for w := range words(o.Title) {
			delete(t, w)
		}
	}
	if len(t) == 0 {
		return 0
	}
	hit := 0
	for w := range t {
		if s[w] {
			hit++
		}
	}
	return float64(hit) / float64(len(t))
}

// Overlap is the share of the title's words that appear in the subject.
func Overlap(title, subject string) float64 {
	t, s := words(title), words(subject)
	if len(t) == 0 {
		return 0
	}
	hit := 0
	for w := range t {
		if s[w] {
			hit++
		}
	}
	return float64(hit) / float64(len(t))
}

var stopWords = map[string]bool{"the": true, "a": true, "an": true, "and": true, "or": true, "of": true, "to": true, "in": true,
	"on": true, "for": true, "your": true, "my": true, "is": true, "re": true, "fwd": true, "fw": true, "with": true, "at": true}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) > 1 && !stopWords[w] {
			out[w] = true
		}
	}
	return out
}

func when(s *string) *time.Time {
	if s == nil {
		return nil
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(*s))
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}

func clamp01(v float64) float64 {
	switch {
	case v != v || v < 0:
		return 0
	case v > 1:
		return 1
	}
	return v
}
