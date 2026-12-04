package appwire

import (
	"encoding/json"
	"testing"
)

type fakeOrderMaker struct {
	Engine
	made []OrderCreate
}

func (f *fakeOrderMaker) CreateOrder(in OrderCreate) (Order, error) {
	f.made = append(f.made, in)
	return Order{ID: "o1", Title: in.Does, Workstream: in.Workstream, State: OrderProposed}, nil
}

func (f *fakeOrderMaker) PreviewOrder(when string) (OrderPreview, error) {
	return OrderPreview{When: when}, nil
}

// orders.create REFUSES AT THE DOOR what could never be a workstream's order,
// and trims what it passes on.
func TestOrdersCreateChecksItsWords(t *testing.T) {
	f := &fakeOrderMaker{}
	for _, params := range []string{
		`{"when":"every 1d","does":"","workstream":"w"}`,
		`{"when":"","does":"draft it","workstream":"w"}`,
		`{"when":"every 1d","does":"draft it","workstream":""}`,
		`{"when":"every 1d","does":"draft it","workstream":"a\nb"}`,
		`{"when":"every 1d","does":"draft it","workstream":"w","budget_per_run_usd":0}`,
	} {
		if _, err := methods["orders.create"].call(f, json.RawMessage(params)); wireCode(t, err) != CodeBadParams {
			t.Fatalf("%s: %v", params, err)
		}
	}
	out, err := methods["orders.create"].call(f, json.RawMessage(`{"when":" every 1d ","does":" draft it ","workstream":" w "}`))
	if err != nil || len(f.made) != 1 || f.made[0].Does != "draft it" || f.made[0].Workstream != "w" || f.made[0].When != "every 1d" {
		t.Fatalf("made %+v, %v, %v", f.made, out, err)
	}
	p, err := methods["orders.preview"].call(f, json.RawMessage(`{"when":"every 1d"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	if string(raw) != `{"when":"every 1d","when_exact":"","next_runs":[]}` {
		t.Fatalf("preview = %s", raw)
	}
	if _, err := methods["orders.preview"].call(f, json.RawMessage(`{"when":" "}`)); wireCode(t, err) != CodeBadParams {
		t.Fatalf("an empty when was previewed: %v", err)
	}
}

func TestTheWorkstreamOrdersWordIsSaidOnlyByAnEngineThatMakesThem(t *testing.T) {
	if h := withWorkstreamOrdersFeature(Hello{}, &fakeOrderMaker{}); len(h.Features) != 3 || h.Features[0] != FeatureWorkstreamOrders || h.Features[1] != FeatureWorkstreamReminders || h.Features[2] != FeaturePlainWatches {
		t.Fatalf("hello = %+v", h)
	}
	type plain struct{ Engine }
	if h := withWorkstreamOrdersFeature(Hello{}, plain{}); len(h.Features) != 0 {
		t.Fatalf("an engine that makes no orders said %v", h.Features)
	}
}

// A REMINDER AND A WATCH come through the same door: a kind nobody knows, a
// watch with no condition or nothing to look at, and a look at two things are
// refused there.
func TestOrdersCreateTakesARemindersAndAWatchsWords(t *testing.T) {
	f := &fakeOrderMaker{}
	for _, params := range []string{
		`{"kind":"nudge","when":"in 2h","does":"call back","workstream":"w"}`,
		`{"kind":"watch","when":"every 1h","does":"it came","workstream":"w","look":{"files":"*.txt"}}`,
		`{"kind":"watch","when":"every 1h","does":"it came","workstream":"w","condition":"a reply came"}`,
		`{"kind":"watch","when":"every 1h","does":"it came","workstream":"w","condition":"a reply came","look":{"files":"*.txt","command":"ls"}}`,
		`{"kind":"reminder","when":"in 2h","does":"call back","workstream":"w","condition":"a reply came"}`,
	} {
		if _, err := methods["orders.create"].call(f, json.RawMessage(params)); wireCode(t, err) != CodeBadParams {
			t.Fatalf("%s: %v", params, err)
		}
	}
	if _, err := methods["orders.create"].call(f, json.RawMessage(`{"kind":"watch","when":"every 1h","does":" it came ","workstream":"w","condition":" a reply came ","look":{"files":"*.txt"}}`)); err != nil {
		t.Fatal(err)
	}
	if got := f.made[len(f.made)-1]; got.Kind != OrderKindWatch || got.Condition != "a reply came" || got.Does != "it came" || got.Look == nil || got.Look.Files != "*.txt" {
		t.Fatalf("made %+v", got)
	}
}

// A PLAIN-WORDS WATCH is its own kind of look (look.afi), never a watch with
// no look: afi stands alone, and every other watch still looks at exactly one
// of a command, files or a tool.
func TestOrdersCreateTakesAPlainWordsWatch(t *testing.T) {
	f := &fakeOrderMaker{}
	for _, params := range []string{
		`{"kind":"watch","when":"every 1h","does":"it came","workstream":"w","condition":"a reply came","look":{"afi":true,"files":"*.txt"}}`,
		`{"kind":"watch","when":"every 1h","does":"it came","workstream":"w","condition":"a reply came","look":{}}`,
	} {
		if _, err := methods["orders.create"].call(f, json.RawMessage(params)); wireCode(t, err) != CodeBadParams {
			t.Fatalf("%s: %v", params, err)
		}
	}
	if _, err := methods["orders.create"].call(f, json.RawMessage(`{"kind":"watch","when":"every 1h","does":"it came","workstream":"w","condition":"a reply came","look":{"afi":true}}`)); err != nil {
		t.Fatal(err)
	}
	if got := f.made[len(f.made)-1]; got.Look == nil || !got.Look.Afi {
		t.Fatalf("made %+v", got)
	}
}
