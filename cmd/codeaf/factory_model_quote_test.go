package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factoryrun "github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestQuotedFactoryJobRestoresOverrunHoldOnAnotherStage(t *testing.T) {
	st, _ := chatSpendFloor(t)
	job, err := st.Create(factory.Item{Repo: "acme/api", Cap: 5, Stream: &factory.Stream{Spent: 1},
		ModelQuote: &factory.JobModelQuote{ID: "approved", Model: "test/quoted", USD: .02, BeforeUSD: 1}})
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0
	client, err := provider.NewClient(provider.Config{
		BaseURL: "https://openrouter.ai/api/v1", APIKey: "fixture", Model: "test/quoted",
		ModelPrice: func(string) (float64, float64, bool) { return 0.00001, 0.0001, true },
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodGet {
				body := `{"data":{"endpoints":[{"pricing":{"prompt":"0.00001","completion":"0.0001"}}]}}`
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
			attempts++
			body := `{"model":"test/quoted","choices":[{"message":{"role":"assistant","content":"do not use"},"finish_reason":"stop"}],"usage":{"cost":0.20}}`
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	messages := []ai.Message{judgeMessage("user", "quoted work")}
	first := &stageBudget{floor: st, item: job}
	quote, err := first.ModelQuote()
	if err != nil {
		t.Fatal(err)
	}
	reply, err := client.CompleteWithinQuote(t.Context(), quote, messages, 512)
	if !errors.Is(err, provider.ErrQuoteOverrun) || reply == nil || reply.Usage == nil {
		t.Fatalf("first stage: reply=%+v err=%v", reply, err)
	}
	first.Spend(*reply.Usage.Cost) // Bank through the existing stage spend owner.
	saved, err := st.Get(job.ID)
	if err != nil || saved.ModelQuote.Hold != factory.QuoteHoldOverrun || saved.ModelQuote.ChargedUSD != .2 || factory.JobLifetimeSpent(saved) != 1.2 {
		t.Fatalf("settlement: job=%+v err=%v", saved, err)
	}
	second := &stageBudget{floor: st, item: api.ToItem(api.WorkerJob(saved))}
	quote, err = second.ModelQuote()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CompleteWithinQuote(t.Context(), quote, messages, 512); !errors.Is(err, provider.ErrQuoteOverrun) || attempts != 1 {
		t.Fatalf("later stage: attempts=%d err=%v", attempts, err)
	}
	report, ok := factoryrun.Diff(job, saved)
	job.State = factory.StateRunning
	if err := factoryrun.ApplyReport(&job, api.ToWorkerReport(api.FromRunReport(report)), saved.Changed); !ok || err != nil ||
		job.ModelQuote.Hold != factory.QuoteHoldOverrun || job.ModelQuote.ChargedUSD != .2 {
		t.Fatalf("worker settlement: job=%+v ok=%v err=%v", job, ok, err)
	}
}

func TestFactoryRunnerReconciledQuoteCanBeUsedAgain(t *testing.T) {
	st, _ := chatSpendFloor(t)
	job, err := st.Create(factory.Item{Repo: "acme/api", ModelQuote: &factory.JobModelQuote{ID: "late", Model: "test/quoted", USD: .01}})
	if err != nil {
		t.Fatal(err)
	}
	quote := modelQuoteForJob(st, job)
	for _, step := range []struct {
		spent float64
		hold  error
		want  string
	}{{0, provider.ErrQuoteUnconfirmed, factory.QuoteHoldUnconfirmed}, {.001, nil, ""}} {
		if err := quote.SaveSpend(step.spent, step.hold); err != nil {
			t.Fatal(err)
		}
		saved, err := st.Get(job.ID)
		if err != nil || saved.ModelQuote.Hold != step.want {
			t.Fatalf("runner quote %+v, %v", saved.ModelQuote, err)
		}
		if err := factoryrun.ApplyThreadModelQuote(&job, saved.ModelQuote); err != nil || job.ModelQuote.Hold != step.want {
			t.Fatalf("server quote %+v, %v", job.ModelQuote, err)
		}
	}
	if spent, err := modelQuoteForJob(st, job).LoadSpend(); err != nil || spent != .001 {
		t.Fatalf("next stage spent %v, err %v", spent, err)
	}
}
