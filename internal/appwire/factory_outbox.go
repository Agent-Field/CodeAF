package appwire

import (
	"context"
	"strings"
	"time"
)

// FeatureFactoryOutbox is the hello word for the factory outbox: replies a
// person writes while the factory is unreachable are kept by this engine and
// sent, in order, once it answers again (EF6 "they send when it's back").
//
//	factory.outbox_add  {answer: FactoryJobAnswerParams} -> FactoryOutboxItem
//	factory.outbox      {factory?}                        -> {items: [FactoryOutboxItem]}
//	factory.outbox_drop {id}                              -> {}
//
// Only a job answer is kept: it names its question and the job revision it
// was written against, so a send after the factory returns is refused, not
// doubled, when the question was answered or the job moved meanwhile. Such an
// item stays as failed, with the factory's words, until the person drops it.
const FeatureFactoryOutbox = "factory.outbox"

// FactoryOutboxMost is how many replies one engine keeps waiting.
const FactoryOutboxMost = 100

type FactoryOutboxItem struct {
	ID     string                 `json:"id"`
	At     time.Time              `json:"at"`
	Answer FactoryJobAnswerParams `json:"answer"`
	// State is waiting (not sent yet), or failed (the factory refused it;
	// Error says why). A sent item leaves the outbox.
	State     string     `json:"state" enum:"waiting,failed"`
	Tries     int        `json:"tries"`
	LastTried *time.Time `json:"last_tried,omitempty"`
	Error     string     `json:"error,omitempty"`
}

type FactoryOutboxList struct {
	Items []FactoryOutboxItem `json:"items"`
}

type FactoryOutboxAddParams struct {
	Answer FactoryJobAnswerParams `json:"answer"`
}

type FactoryOutboxRef struct {
	Factory string `json:"factory,omitempty"`
}

type FactoryOutbox interface {
	FactoryOutboxAdd(ctx context.Context, a FactoryJobAnswerParams) (FactoryOutboxItem, error)
	FactoryOutboxList(ctx context.Context, factory string) (FactoryOutboxList, error)
	FactoryOutboxDrop(ctx context.Context, id string) error
}

func withFactoryOutboxFeature(h Hello, e Engine) Hello {
	if _, ok := e.(FactoryOutbox); ok {
		h = withFeature(h, FeatureFactoryOutbox)
	}
	return h
}

func outboxOf(e Engine) (FactoryOutbox, error) {
	o, ok := e.(FactoryOutbox)
	if !ok {
		return nil, Errorf(CodeUnknownMethod, "this engine does not keep replies for later")
	}
	return o, nil
}

func init() {
	methods["factory.outbox_add"] = typed(func(e Engine, p FactoryOutboxAddParams) (*FactoryOutboxItem, error) {
		o, err := outboxOf(e)
		if err != nil {
			return nil, err
		}
		if err := prepJobAnswer(&p.Answer); err != nil {
			return nil, err
		}
		item, err := o.FactoryOutboxAdd(context.Background(), p.Answer)
		return &item, err
	})
	methods["factory.outbox"] = typed(func(e Engine, p FactoryOutboxRef) (*FactoryOutboxList, error) {
		o, err := outboxOf(e)
		if err != nil {
			return nil, err
		}
		out, err := o.FactoryOutboxList(context.Background(), strings.TrimSpace(p.Factory))
		if out.Items == nil {
			out.Items = []FactoryOutboxItem{}
		}
		return &out, err
	})
	methods["factory.outbox_drop"] = typed(func(e Engine, p IDParams) (*Empty, error) {
		o, err := outboxOf(e)
		if err != nil {
			return nil, err
		}
		if e := needID("factory.outbox_drop", p.ID); e != nil {
			return nil, e
		}
		return &Empty{}, o.FactoryOutboxDrop(context.Background(), p.ID)
	})
}
