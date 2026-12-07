//go:build e2e

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/modelsource"
)

func TestLiveAfiBriefUsesQuotedOpenRouterModel(t *testing.T) {
	if os.Getenv("CODEAF_LIVE_AFI") != "1" {
		t.Skip("set CODEAF_LIVE_AFI=1 to make one paid OpenRouter request")
	}
	if liveFactoryKey == "" {
		t.Fatal("configured OpenRouter key unavailable")
	}
	const model = "deepseek/deepseek-v4.1-flash-1017"
	const token = "afi-live-fixture"
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetOrgKey(modelsource.DefaultID, liveFactoryKey, "owner", ""); err != nil {
		t.Fatal("could not keep the model credential in the test store")
	}
	if _, err := st.ChangeSpending(func(s *factory.Spending) error {
		s.DefaultModel = model
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var clock atomic.Value
	clock.Store(time.Now().UTC())
	var calls atomic.Int32
	h := serve.New(factory.Seam{GitHub: func(context.Context) (factory.GitHubLink, error) {
		return factory.GitHubLink{Login: "owner"}, nil
	}}, serve.Config{
		Mode: api.FactorySolo, OperatorLogin: "owner", Store: st, AccessToken: token, TokensPath: filepath.Join(dir, "tokens.json"),
		Now:           func() time.Time { return clock.Load().(time.Time) },
		AfiBriefModel: func() string { return factoryWorkstreamAgentModel(st, nil, dir) },
		AfiBriefPrice: factoryAfiPrice(liveFactoryProfileDir()),
		AfiBriefRun: func(ctx context.Context, key, selected, input string, price factory.AfiPrice) (string, float64, error) {
			if selected != model || calls.Add(1) != 1 {
				t.Errorf("unexpected Afi call using %s", selected)
				return "", 0, context.Canceled
			}
			text, usd, err := factoryAfiComplete(ctx, key, selected, input, price)
			if err != nil {
				t.Errorf("live model call failed: %v", err)
			}
			return text, usd, err
		},
	})
	t.Cleanup(h.Close)
	call := func(method, path string, rev int, body, out any, want int) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+token)
		if rev >= 0 {
			r.Header.Set("If-Match", strconv.Itoa(rev))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s returned %d, want %d", method, path, w.Code, want)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var ws api.Workstream
	call(http.MethodPost, "/v1/workstreams", -1, api.WorkstreamNew{Name: "Afi live check"}, &ws, http.StatusCreated)
	call(http.MethodPost, "/v1/workstreams/"+ws.ID+"/tasks", -1,
		api.TaskCreate{Title: "Review the daily plan", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "owner"}}, nil, http.StatusCreated)

	settings := factory.AfiBriefSettings{
		Space: "org", Timezone: "UTC", DailyCapUSD: 0.05, WriteThrough: true, NotesPerDay: 1,
	}
	configure := factory.AfiBriefConfigure{AfiBriefSettings: settings}
	call(http.MethodPut, "/v1/afi/brief/configure", 0, configure, nil, http.StatusConflict)
	var quote factory.AfiBriefQuote
	call(http.MethodPost, "/v1/afi/brief/quote", 0, settings, &quote, http.StatusOK)
	if quote.Model != model || quote.RunUSD <= 0 || quote.RunUSD > settings.DailyCapUSD || quote.NextRun.IsZero() || calls.Load() != 0 {
		t.Fatalf("unexpected quote model=%s price=%g", quote.Model, quote.RunUSD)
	}
	configure.QuoteID = quote.ID
	call(http.MethodPut, "/v1/afi/brief/configure", 0, configure, nil, http.StatusOK)
	clock.Store(quote.NextRun.Add(time.Second))
	for deadline := time.Now().Add(95 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		var read struct {
			Entries []factory.AfiBriefEntry `json:"entries"`
		}
		call(http.MethodGet, "/v1/afi/brief?space=org", -1, nil, &read, http.StatusOK)
		if len(read.Entries) == 0 {
			continue
		}
		entry := read.Entries[0]
		if calls.Load() != 1 || len(read.Entries) != 1 || entry.Model != model ||
			entry.SpendUSD <= 0 || entry.SpendUSD > quote.RunUSD || len(entry.Paragraphs) == 0 {
			t.Fatalf("unexpected brief receipt: model=%s spend=%g calls=%d", entry.Model, entry.SpendUSD, calls.Load())
		}
		t.Logf("scheduled calls=%d request_model=%s response_model=%s spend_usd=%.8f approved_usd=%.8f", calls.Load(), model, entry.Model, entry.SpendUSD, quote.RunUSD)
		return
	}
	t.Fatalf("approved brief did not appear, calls=%d", calls.Load())
}
