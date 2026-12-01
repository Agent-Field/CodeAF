// Package phoneaside binds a read-only explanation to a decision and a fixed evidence snapshot.
package phoneaside

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

var ErrStale = errors.New("revision_changed")
var ErrMissing = errors.New("not_found")
var ErrQuote = errors.New("quote_expired")
var ErrInput = errors.New("bad_call")

type Anchor struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
}

func (a Anchor) Valid() bool { return len(a.ID) > 0 && len(a.ID) <= 256 && len(a.Revision) == 32 }

type Fact struct {
	Ref  phonefeed.Ref `json:"ref"`
	Text string        `json:"text"`
}

type Evidence struct {
	V        int           `json:"v"`
	Anchor   Anchor        `json:"anchor"`
	Object   phonefeed.Ref `json:"object"`
	Snapshot string        `json:"snapshot"`
	Title    string        `json:"title"`
	Facts    []Fact        `json:"facts"`
	Proof    *FactoryProof `json:"proof,omitempty"`
}

type FactoryProof struct {
	Claims []ProofClaim `json:"claims,omitempty"`
	Tests  []ProofTest  `json:"tests,omitempty"`
	Files  []string     `json:"files,omitempty"`
	PR     *ProofPR     `json:"pr,omitempty"`
}

type ProofClaim struct {
	Text   string `json:"text"`
	Proven bool   `json:"proven"`
	Kind   string `json:"kind,omitempty"`
	Ref    string `json:"ref,omitempty"`
}

type ProofTest struct {
	Step    string `json:"step"`
	Command string `json:"command,omitempty"`
	Passed  int    `json:"passed"`
	Failed  int    `json:"failed"`
	Skipped int    `json:"skipped"`
}

type ProofPR struct {
	Number int          `json:"number"`
	URL    string       `json:"url,omitempty"`
	CI     string       `json:"ci,omitempty"`
	Checks []ProofCheck `json:"checks,omitempty"`
}

type ProofCheck struct {
	Name  string `json:"name"`
	State string `json:"state"`
	URL   string `json:"url,omitempty"`
}

func (e Evidence) WithFactoryProof(proof FactoryProof) Evidence {
	if len(proof.Claims)+len(proof.Tests)+len(proof.Files) == 0 && proof.PR == nil {
		return e
	}
	e.Proof = &proof
	e.Snapshot = ""
	e.Snapshot = phonefeed.Revision(e)
	return e
}

func Capture(a Anchor, object phonefeed.Ref, title string, facts []Fact) Evidence {
	bounded := make([]Fact, 0, min(10, len(facts)))
	for _, fact := range facts[:min(10, len(facts))] {
		fact.Text = phonefeed.DisplayText(strings.TrimSpace(fact.Text), 700)
		if fact.Text != "" {
			bounded = append(bounded, fact)
		}
	}
	e := Evidence{V: 1, Anchor: a, Object: object, Title: phonefeed.DisplayText(title, 300), Facts: bounded}
	e.Snapshot = phonefeed.Revision(e)
	return e
}

type Ask struct {
	Anchor
	Question string `json:"question"`
	Model    string `json:"model,omitempty"`
}

type Quote struct {
	V        int       `json:"v"`
	Token    string    `json:"token"`
	Snapshot string    `json:"snapshot"`
	Model    string    `json:"model,omitempty"`
	USD      float64   `json:"usd"`
	Currency string    `json:"currency"`
	Expires  time.Time `json:"expires_at"`
}

type Commit struct {
	Key   string `json:"key"`
	Token string `json:"token"`
}

type Thread struct {
	V        int       `json:"v"`
	ID       string    `json:"id"`
	Anchor   Anchor    `json:"anchor"`
	Snapshot string    `json:"snapshot"`
	Question string    `json:"question"`
	Answer   string    `json:"answer"`
	Model    string    `json:"model,omitempty"`
	USD      float64   `json:"usd"`
	Expires  time.Time `json:"expires_at"`
}

type Model interface {
	QuotePhoneAside(context.Context, string, string) (float64, string, error)
	AnswerPhoneAside(context.Context, string, string, float64, string) (string, float64, error)
}

type pending struct {
	scope    string
	price    Quote
	anchor   Anchor
	question string
	input    string
	route    string
	answer   string
}

type Quotes struct {
	mu      sync.Mutex
	pending map[string]pending
}

func (q *Quotes) Issue(ctx context.Context, scope string, ask Ask, ev Evidence, now time.Time, model Model) (Quote, error) {
	question := strings.TrimSpace(ask.Question)
	if question == "" || len(question) > 1000 || len(ask.Model) > 200 {
		return Quote{}, ErrInput
	}
	var facts strings.Builder
	for _, fact := range ev.Facts {
		fmt.Fprintf(&facts, "\n[%s %s] %s", fact.Ref.Kind, fact.Ref.ID, fact.Text)
	}
	answer := ev.Title + facts.String()
	input := "Evidence: " + answer + "\n\nQuestion about this evidence: " + question
	p := pending{scope: scope, anchor: ev.Anchor, question: question, input: input, answer: answer}
	p.price = Quote{V: 1, Token: uuid.NewString(), Snapshot: ev.Snapshot, Model: ask.Model, Currency: "USD", Expires: now.Add(2 * time.Minute)}
	if ask.Model != "" {
		if model == nil {
			return Quote{}, errors.New("model_unavailable")
		}
		usd, route, err := model.QuotePhoneAside(ctx, ask.Model, p.input)
		if err != nil {
			return Quote{}, err
		}
		p.price.USD, p.route = usd, route
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pending == nil {
		q.pending = map[string]pending{}
	}
	for key, row := range q.pending {
		if !now.Before(row.price.Expires) {
			delete(q.pending, key)
		}
	}
	if len(q.pending) >= 128 {
		return Quote{}, errors.New("busy")
	}
	q.pending[p.price.Token] = p
	return p.price, nil
}

func (q *Quotes) Anchor(scope, token string, now time.Time) (Anchor, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	p, ok := q.pending[token]
	return p.anchor, ok && p.scope == scope && now.Before(p.price.Expires)
}

// Run consumes the quote before the first possible model request. The caller
// checks access to the same decision revision immediately before running it.
func (q *Quotes) Run(ctx context.Context, scope string, c Commit, now time.Time, model Model) (Thread, error) {
	q.mu.Lock()
	p, ok := q.pending[c.Token]
	if ok && p.scope == scope {
		delete(q.pending, c.Token)
	}
	q.mu.Unlock()
	if !ok || p.scope != scope || !now.Before(p.price.Expires) {
		return Thread{}, ErrQuote
	}
	answer, usd := p.answer, 0.0
	if p.price.Model != "" {
		if model == nil {
			return Thread{}, errors.New("model_unavailable")
		}
		var err error
		answer, usd, err = model.AnswerPhoneAside(ctx, p.price.Model, p.input, p.price.USD, p.route)
		if err != nil {
			return Thread{}, err
		}
	}
	return Thread{V: 1, ID: c.Key, Anchor: p.anchor, Snapshot: p.price.Snapshot,
		Question: p.question, Answer: phonefeed.DisplayText(answer, 8000),
		Model: p.price.Model, USD: usd, Expires: now.Add(24 * time.Hour)}, nil
}
