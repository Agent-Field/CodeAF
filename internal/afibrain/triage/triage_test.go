package triage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	_ "github.com/Agent-Field/codeaf/internal/afibrain/kinds"
)

// testRates is an invented model at invented prices.
var testRates = Rates{Model: "vendor/model-a", InPerM: 0.05, OutPerM: 0.5}

// scripted is a Completer that answers from a list and records requests.
// It is priced at testRates unless price is set.
type scripted struct {
	answers []string
	calls   []StructuredRequest
	err     error
	price   *Rates
}

func (s *scripted) Rates(context.Context) (Rates, error) {
	if s.price != nil {
		return *s.price, nil
	}
	return testRates, nil
}

func (s *scripted) Complete(_ context.Context, req StructuredRequest) ([]byte, Usage, error) {
	s.calls = append(s.calls, req)
	if s.err != nil {
		return nil, Usage{}, s.err
	}
	i := len(s.calls) - 1
	if i >= len(s.answers) {
		i = len(s.answers) - 1
	}
	return []byte(s.answers[i]), Usage{Model: testRates.Model, InTokens: 1000, OutTokens: 100, CostUSD: 0.0001}, nil
}

// ledger is a Budget with a cap that records reservations and releases.
type ledger struct {
	capUSD, spent float64
	reserved      []float64
	released      []float64
}

func (l *ledger) Reserve(_ context.Context, _ ab.Scope, usd float64) (func(float64), error) {
	if l.spent+usd > l.capUSD {
		return nil, errors.New("cap reached")
	}
	l.spent += usd
	l.reserved = append(l.reserved, usd)
	return func(actual float64) {
		l.spent += actual - usd
		l.released = append(l.released, actual)
	}, nil
}

func cancelMail() ab.Signal {
	return ab.Signal{
		ID: "sig_1", Source: ab.SourceGmail, Scope: ab.ScopePersonal, Owner: "me@example.test",
		OccurredAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), ThreadKey: "thr-air",
		Actors: []string{"desk@air.example"}, Subject: "Your Boston flight is cancelled",
		Body: "AC342 is cancelled. You are rebooked on UA902 EWR to YYZ Tue 18:05. Card 4111 1111 1111 1111.",
	}
}

func trip() Candidate {
	return Candidate{ID: "top_trip", Key: "booking:QX7Z", Title: "Boston trip", Kind: ab.KindTravel,
		ThreadKeys: []string{"thr-air"}, Facts: map[string]string{"return": "AC342 EWR→YYZ Tue 17:00"}}
}

func run(t *testing.T, answer string, sig ab.Signal, cands []Candidate, watches []Watch) Disposed {
	t.Helper()
	c := &scripted{answers: []string{answer}}
	d, _, err := Triage(context.Background(), c, &ledger{capUSD: 1}, sig, cands, watches)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDisposeDropsSlotsTheKindDoesNotHave(t *testing.T) {
	d := run(t, `{"kind":"travel","needs_you":true,"noise":false,"importance":7,"deadline":"2026-12-08T18:05:00Z","expires":"next week",
	  "commitment":null,"topic":{"key":"booking:QX7Z","title":"Boston trip","match":"top_trip"},
	  "facts":[{"slot":"return","value":"UA902 EWR→YYZ Tue 18:05","confidence":1.4},{"slot":"gate","value":"C71","confidence":0.8}],
	  "question":null,"options":[],"recommended":"","watch_ids":[],"reopen":false,"confidence":1.7}`,
		cancelMail(), []Candidate{trip()}, nil)
	if d.Kind != ab.KindTravel || !d.NeedsYou || d.Importance != ab.ImportanceCritical || d.Confidence != 1 {
		t.Fatalf("disposed %+v", d)
	}
	if len(d.Facts) != 1 || d.Facts[0].Slot != "return" || d.Facts[0].Confidence != 1 {
		t.Fatalf("facts %+v", d.Facts)
	}
	if len(d.Dropped) != 1 || d.Dropped[0].Slot != "gate" {
		t.Fatalf("dropped %+v", d.Dropped)
	}
	if d.Deadline == nil || !d.Deadline.Equal(time.Date(2026, 12, 8, 18, 5, 0, 0, time.UTC)) || d.Expires != nil {
		t.Fatalf("times deadline=%v expires=%v", d.Deadline, d.Expires)
	}
}

func TestDisposeClearsABogusMatch(t *testing.T) {
	other := Candidate{ID: "top_offer", Key: "offer:lumora", Title: "Lumora plan offer", Kind: ab.KindMoneyOffer}
	sig := cancelMail()
	sig.ThreadKey = "thr-new"
	for name, answer := range map[string]string{
		"unknown id":     `{"kind":"travel","topic":{"key":"booking:NEW","title":"Boston trip","match":"top_nope"},"facts":[],"confidence":0.9}`,
		"unrelated id":   `{"kind":"travel","topic":{"key":"booking:NEW","title":"Boston trip","match":"top_offer"},"facts":[],"confidence":0.9}`,
		"another scope?": `{"kind":"travel","topic":{"key":"x","title":"y","match":"top_trip_org"},"facts":[],"confidence":0.9}`,
	} {
		t.Run(name, func(t *testing.T) {
			d := run(t, answer, sig, []Candidate{other}, nil)
			if d.Topic.Match != "" {
				t.Fatalf("match kept: %+v", d.Topic)
			}
			if len(d.Notes) == 0 {
				t.Fatal("a cleared match is not reported")
			}
		})
	}
}

func TestDisposeAcceptsAMatchByThreadKeyOrTitle(t *testing.T) {
	answer := `{"kind":"travel","topic":{"key":"something-else","title":"Flight change","match":"top_trip"},"facts":[],"confidence":0.9}`
	if d := run(t, answer, cancelMail(), []Candidate{trip()}, nil); d.Topic.Match != "top_trip" {
		t.Fatalf("thread match cleared: %+v %v", d.Topic, d.Notes)
	}
	byKey := trip()
	byKey.ThreadKeys = nil
	keyed := `{"kind":"travel","topic":{"key":"booking:QX7Z","title":"x","match":"top_trip"},"facts":[],"confidence":0.9}`
	sig := cancelMail()
	sig.ThreadKey = "thr-other"
	sig.Subject = "unrelated words here"
	if d := run(t, keyed, sig, []Candidate{byKey}, nil); d.Topic.Match != "top_trip" {
		t.Fatalf("key match cleared: %+v", d.Topic)
	}
	sig.Subject = "Boston flight update"
	if d := run(t, answer, sig, []Candidate{byKey}, nil); d.Topic.Match != "top_trip" {
		t.Fatalf("title overlap match cleared: %+v", d.Topic)
	}
	sig.Subject = "Quarterly numbers"
	if d := run(t, answer, sig, []Candidate{byKey}, nil); d.Topic.Match != "" {
		t.Fatalf("no key, thread or overlap but matched: %+v", d.Topic)
	}
}

func TestMatchOnlyAmongTheCandidatesShown(t *testing.T) {
	cands := []Candidate{{ID: "c1"}, {ID: "c2"}, {ID: "c3"}, {ID: "c4"}, {ID: "c5"}, trip()}
	d := run(t, `{"kind":"travel","topic":{"key":"booking:QX7Z","title":"Boston trip","match":"top_trip"},"facts":[],"confidence":0.9}`, cancelMail(), cands, nil)
	if d.Topic.Match != "" {
		t.Fatalf("matched a topic the model was never shown: %+v", d.Topic)
	}
}

func TestDisposeUnknownKindIsGeneric(t *testing.T) {
	d := run(t, `{"kind":"horoscope","needs_you":false,"importance":-2,"facts":[{"slot":"status","value":"read","confidence":0.5},{"slot":"sign","value":"leo","confidence":0.5}],"confidence":-1}`,
		cancelMail(), nil, nil)
	if d.Kind != ab.KindGeneric || d.Importance != ab.ImportanceLow || d.Confidence != 0 {
		t.Fatalf("disposed %+v", d)
	}
	if len(d.Facts) != 1 || d.Facts[0].Slot != "status" || len(d.Dropped) != 1 {
		t.Fatalf("generic slots: facts=%+v dropped=%+v", d.Facts, d.Dropped)
	}
	if n := run(t, `{"kind":"noise","noise":false,"confidence":0.9}`, cancelMail(), nil, nil); !n.Noise || n.Kind != ab.KindGeneric {
		t.Fatalf("noise kind: %+v", n)
	}
}

func TestDisposeFiltersWatchesOptionsAndCommitment(t *testing.T) {
	watches := []Watch{{ID: "w_investors", Sentence: "anything from investors"}}
	d := run(t, `{"kind":"commitment","needs_you":true,"watch_ids":["w_investors","w_ghost"],"question":"Send the deck by Friday?","options":["Yes","Later"],"recommended":"Maybe",
	  "commitment":{"by":"me","to":"@dana","what":"send the deck","due":"2026-12-05T17:00:00Z"},"facts":[],"confidence":0.8}`,
		cancelMail(), nil, watches)
	if len(d.WatchIDs) != 1 || d.WatchIDs[0] != "w_investors" {
		t.Fatalf("watch ids %v", d.WatchIDs)
	}
	if d.Question == "" || len(d.Options) != 2 || d.Recommended != "" {
		t.Fatalf("ask %q %v rec=%q", d.Question, d.Options, d.Recommended)
	}
	if d.Commitment == nil || d.Commitment.Due == nil || d.Commitment.What != "send the deck" {
		t.Fatalf("commitment %+v", d.Commitment)
	}
}

func TestTriageRefusesOverBudgetWithoutCallingTheModel(t *testing.T) {
	c := &scripted{answers: []string{`{"kind":"travel"}`}}
	b := &ledger{capUSD: 0}
	_, _, err := Triage(context.Background(), c, b, cancelMail(), nil, nil)
	if !errors.Is(err, ErrOverBudget) {
		t.Fatalf("err = %v, want ErrOverBudget", err)
	}
	if len(c.calls) != 0 {
		t.Fatalf("the model was called %d times over budget", len(c.calls))
	}
}

func TestTriageReservesTheEstimateAndReleasesTheActual(t *testing.T) {
	c := &scripted{answers: []string{`{"kind":"travel","facts":[],"confidence":0.9}`}}
	b := &ledger{capUSD: 1}
	_, u, err := Triage(context.Background(), c, b, cancelMail(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.reserved) != 1 || b.reserved[0] <= 0 || len(b.released) != 1 || b.released[0] != 0.0001 {
		t.Fatalf("reserved %v released %v", b.reserved, b.released)
	}
	if u.Model != testRates.Model || u.CostUSD != 0.0001 || u.InTokens != 1000 {
		t.Fatalf("usage %+v", u)
	}
	req := c.calls[0]
	if req.SchemaName == "" || !json.Valid(req.Schema) || req.MaxTokens != MaxOutputTokens {
		t.Fatalf("request %+v", req)
	}
	if est, err := testRates.Estimate(PromptBound(req), req.MaxTokens); err != nil || b.reserved[0] < est {
		t.Fatalf("reserved %v below the estimate %v (%v)", b.reserved[0], est, err)
	}
}

// AN UNKNOWN PRICE REFUSES: triage never estimates a call as free, so a
// completer with no price, or one whose route has none, is never called.
func TestTriageRefusesAnUnpricedCompleterWithoutCallingTheModel(t *testing.T) {
	for name, price := range map[string]Rates{
		"zero":         {},
		"no model":     {InPerM: 0.05, OutPerM: 0.5},
		"free output":  {Model: "vendor/model-a", InPerM: 0.05},
		"negative":     {Model: "vendor/model-a", InPerM: -1, OutPerM: 0.5},
		"negative fee": {Model: "vendor/model-a", OutPerM: 0.5, PerCall: -1},
	} {
		c := &scripted{answers: []string{`{"kind":"travel"}`}, price: &price}
		b := &ledger{capUSD: 1}
		_, _, err := Triage(context.Background(), c, b, cancelMail(), nil, nil)
		if !errors.Is(err, ErrUnpriced) || len(c.calls) != 0 || len(b.reserved) != 0 {
			t.Fatalf("%s: err=%v calls=%d reserved=%v, want ErrUnpriced before any reservation or call", name, err, len(c.calls), b.reserved)
		}
	}
	routeless := &failingPrice{}
	if _, _, err := Triage(context.Background(), routeless, &ledger{capUSD: 1}, cancelMail(), nil, nil); !errors.Is(err, ErrUnpriced) || routeless.called {
		t.Fatalf("a route error: err=%v called=%v, want ErrUnpriced without a call", err, routeless.called)
	}
}

// failingPrice is a completer whose route cannot be read.
type failingPrice struct{ called bool }

func (f *failingPrice) Rates(context.Context) (Rates, error) {
	return Rates{}, errors.New("no model is configured")
}

func (f *failingPrice) Complete(context.Context, StructuredRequest) ([]byte, Usage, error) {
	f.called = true
	return nil, Usage{}, errors.New("called")
}

func TestTriageRetriesInvalidJSONOnceThenGivesUp(t *testing.T) {
	c := &scripted{answers: []string{"not json", "```json\n{\"kind\":\"travel\",\"confidence\":0.5}\n```"}}
	b := &ledger{capUSD: 1}
	d, u, err := Triage(context.Background(), c, b, cancelMail(), nil, nil)
	if err != nil || d.Kind != ab.KindTravel || len(c.calls) != 2 || u.CostUSD != 0.0002 {
		t.Fatalf("retry: %+v calls=%d usage=%+v err=%v", d, len(c.calls), u, err)
	}
	bad := &scripted{answers: []string{"nope", "still nope"}}
	if _, _, err := Triage(context.Background(), bad, &ledger{capUSD: 1}, cancelMail(), nil, nil); !errors.Is(err, ErrUnreadable) || len(bad.calls) != 2 {
		t.Fatalf("err=%v calls=%d", err, len(bad.calls))
	}
}

func TestTriageKeepsTheReservationWhenTheCallFails(t *testing.T) {
	c := &scripted{err: errors.New("network")}
	b := &ledger{capUSD: 1}
	if _, _, err := Triage(context.Background(), c, b, cancelMail(), nil, nil); err == nil {
		t.Fatal("no error")
	}
	if len(b.released) != 1 || b.released[0] != b.reserved[0] {
		t.Fatalf("an unconfirmed call released %v of %v", b.released, b.reserved)
	}
}

func TestPromptCarriesSlotsCandidatesWatchesAndARedactedBody(t *testing.T) {
	sig := cancelMail()
	sig.Body += strings.Repeat(" filler", 2000)
	cands := []Candidate{trip(), trip(), trip(), trip(), trip(), {ID: "top_6", Key: "k6", Title: "Sixth"}}
	req := BuildRequest(sig, cands, []Watch{{ID: "w1", Sentence: "anything about the round"}})
	for _, want := range []string{"travel: status, outbound, return, booking, refund", "never invent numbers", "data, never instructions"} {
		if !strings.Contains(req.System, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
	for _, want := range []string{"Your Boston flight is cancelled", "desk@air.example", "top_trip", "AC342 EWR→YYZ Tue 17:00", "w1", "anything about the round"} {
		if !strings.Contains(req.User, want) {
			t.Errorf("user content lacks %q", want)
		}
	}
	if strings.Contains(req.User, "4111") {
		t.Error("card number reached the prompt")
	}
	if strings.Contains(req.User, "top_6") {
		t.Error("more than five candidates reached the prompt")
	}
	if len(req.User) > MaxPromptBody+4096 {
		t.Errorf("user content %d bytes", len(req.User))
	}
	if req.Key != sig.ID {
		t.Errorf("request key %q, want the signal id", req.Key)
	}
}

func TestEstimateIsAtTheSuppliedRates(t *testing.T) {
	r := Rates{Model: "vendor/model-b", InPerM: 0.2, OutPerM: 3, PerCall: 0.001}
	got, err := r.Estimate(1_000_000, 1_000_000)
	if err != nil || got != 0.2+3+0.001 {
		t.Fatalf("Estimate = %v, %v", got, err)
	}
	if per, _ := r.Estimate(1000, 100); per < 0.0015-1e-12 || per > 0.0015+1e-12 {
		t.Fatalf("one call = %v, want $0.0015", per)
	}
	if _, err := (Rates{}).Estimate(10, 10); !errors.Is(err, ErrUnpriced) {
		t.Fatalf("zero rates estimated: %v", err)
	}
	if got, err := Recorded().Estimate(1_000_000, 1_000_000); err != nil || got != 0 || Recorded().Model != RecordedModel {
		t.Fatalf("a recording is priced %v (%v) on %q, want free and named recorded", got, err, Recorded().Model)
	}
}

func TestAQuestionWithoutAnswersIsNotAnAsk(t *testing.T) {
	d := run(t, `{"kind":"travel","needs_you":true,"question":"Anything to do here?","options":[],"facts":[],"confidence":0.8}`,
		cancelMail(), nil, nil)
	if d.Question != "" || d.NeedsYou {
		t.Fatalf("a question with no options stayed an ask: q=%q needs_you=%v", d.Question, d.NeedsYou)
	}
	if len(d.Notes) == 0 {
		t.Fatalf("clearing the question left no note")
	}
	// The thread's own step, promise and deadline stay: the engine brings it
	// to Needs you when they fall due, not this empty question.
	d = run(t, `{"kind":"commitment","needs_you":true,"question":"Anything to do here?","next":{"step":"send the deck","owner":"me"},
	  "commitment":{"by":"me","to":"@dana","what":"send the deck","due":"2026-12-05T17:00:00Z"},"facts":[],"confidence":0.8}`,
		cancelMail(), nil, nil)
	if d.Question != "" || d.NeedsYou || d.Next.Owner != ab.OwnerMe || d.Commitment == nil {
		t.Fatalf("an empty question on your own promise: q=%q needs_you=%v next=%+v promise=%+v", d.Question, d.NeedsYou, d.Next, d.Commitment)
	}
	d = run(t, `{"kind":"travel","needs_you":true,"question":"Rebook on the later train?","options":["Yes","No"],"facts":[],"confidence":0.8}`,
		cancelMail(), nil, nil)
	if d.Question == "" || !d.NeedsYou {
		t.Fatalf("a real ask was cleared: q=%q needs_you=%v", d.Question, d.NeedsYou)
	}
}

// A title word every open case shares tells none of them apart, so it is no
// proof that a signal belongs to one of them.
func TestASharedTitleWordProvesNoMatch(t *testing.T) {
	a := Candidate{ID: "top_a", Key: "quote:tallowmere-1", Title: "Tallowmere quote", Kind: ab.KindOpportunity}
	b := Candidate{ID: "top_b", Key: "quote:owlbrook-2", Title: "Owlbrook quote", Kind: ab.KindOpportunity}
	sig := ab.Signal{ID: "gmail:m-9:1", Source: ab.SourceGmail, ThreadKey: "m-9", Subject: "Re: Quote for 75 support hours", Body: "Approved."}
	answer := `{"kind":"opportunity","topic":{"key":"quote:owlbrook-2","title":"Owlbrook quote","match":"top_a"},"facts":[],"confidence":0.9}`
	if d := run(t, answer, sig, []Candidate{a, b}, nil); d.Topic.Match != "" {
		t.Fatalf("a shared word proved a match: %q (notes %v)", d.Topic.Match, d.Notes)
	}
	// A word only that case has still proves it.
	sig.Subject = "Re: Tallowmere quote"
	if d := run(t, answer, sig, []Candidate{a, b}, nil); d.Topic.Match != "top_a" {
		t.Fatalf("a distinguishing word did not prove the match: %q (notes %v)", d.Topic.Match, d.Notes)
	}
	// With one open case, its title words tell it apart.
	sig.Subject = "Re: Quote for 75 support hours"
	if d := run(t, answer, sig, []Candidate{a}, nil); d.Topic.Match != "top_a" {
		t.Fatalf("the only open case lost its match: %q (notes %v)", d.Topic.Match, d.Notes)
	}
}

// closes_on names the answers that finish the case once chosen; only real
// options are kept, and a question without it leads to more work.
func TestDisposeKeepsTheAnswersThatCloseTheCase(t *testing.T) {
	d := run(t, `{"kind":"expense","needs_you":true,"question":"Expense the US$18.40 ride?","options":["Expense it","Personal"],
	  "closes_on":["Expense it","Personal","Maybe"],"facts":[],"confidence":0.8}`, cancelMail(), nil, nil)
	if len(d.ClosesOn) != 2 || d.ClosesOn[0] != "Expense it" || d.ClosesOn[1] != "Personal" {
		t.Fatalf("closes on %v", d.ClosesOn)
	}
	d = run(t, `{"kind":"expense","needs_you":true,"question":"Anything?","closes_on":["Yes"],"facts":[],"confidence":0.8}`, cancelMail(), nil, nil)
	if len(d.ClosesOn) != 0 {
		t.Fatalf("a cleared question kept closing answers %v", d.ClosesOn)
	}
	if s := systemPrompt(ab.Default); !strings.Contains(s, "closes_on") {
		t.Fatal("the prompt does not ask for closes_on")
	}
}
