//go:build e2e

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestLiveChatPictureUsesBoundedQuote(t *testing.T) {
	model := os.Getenv("CODEAF_LIVE_CHAT_PICTURE_MODEL")
	if model == "" {
		t.Skip("set CODEAF_LIVE_CHAT_PICTURE_MODEL to approve one quoted test image")
	}
	if liveFactoryKey == "" {
		t.Fatal("configured OpenRouter key is unavailable")
	}
	_, workspace := wakeEnvironment(t, resolvedTempDir(t))
	b, w, rec := newScopeWire(t)
	var posts atomic.Int32
	client, err := provider.NewMediaClient(provider.Config{
		APIKey: liveFactoryKey, BaseURL: config.DefaultBaseURL, HTTPClient: &http.Client{
			Timeout: 2 * time.Minute,
			Transport: mediaRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodPost && posts.Add(1) != 1 {
					return nil, errors.New("the live picture check permits one generation request")
				}
				return provider.SharedTransport().RoundTrip(r)
			}),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	quoteOnly := os.Getenv("CODEAF_LIVE_CHAT_PICTURE_QUOTE_ONLY") == "1"
	if quoteOnly {
		// Exercise the app's normal catalog lookup with the current provider
		// rates. The quote-only check never calls the generation method.
		t.Setenv("OPENROUTER_API_KEY", liveFactoryKey)
		t.Setenv("CODEAF_BASE_URL", config.DefaultBaseURL)
	} else {
		b.pictureChatRates = func(ctx context.Context, picked string) ([]catalog.ChatImageRates, error) {
			return catalog.ChatImageEndpointRates(ctx, catalog.Options{BaseURL: config.DefaultBaseURL}, picked)
		}
	}
	b.open = func(ask appOpenAsk) (*appConn, error) {
		return appOpenAssembled(remote.Hello{Workspace: ask.Workspace, Session: ask.Transcript}, func(remote.Hello) (*remote.Engine, error) {
			cfg := v3TestConfig(ask.Workspace, session.Place{Dir: filepath.Dir(ask.Transcript)})
			cfg.SessionFile, cfg.Model, cfg.Media = ask.Transcript, liveFactoryModel, client
			cfg.MediaAdmission = func(_ string, asked string) session.MediaAdmission {
				if asked == model {
					return session.MediaAdmission{Model: model}
				}
				return session.MediaAdmission{Message: "unexpected live image model"}
			}
			a, err := session.New(cfg)
			return &remote.Engine{Agent: a, SessionFile: ask.Transcript, Workspace: ask.Workspace}, err
		})
	}
	a, err := mustCreate(t, b, appwire.CreateAsk{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	raw, refuse := w.call(appwire.FeatureChatPictures, appwire.ChatPictureQuoteParams{
		Agent: a.ID, Model: &model, Prompt: "Make one simple square image of a navy blue circle on white.", Aspect: "1:1", Size: "1K", Variants: 1,
	})
	var quote appwire.ChatPictureQuote
	if err := json.Unmarshal(raw, &quote); refuse != nil || err != nil || quote.Model != model ||
		quote.EstimatedUSD == nil || *quote.EstimatedUSD <= 0 || *quote.EstimatedUSD > chatPictureUSDLimit {
		t.Fatalf("no bounded quote for %s before any send: %v", model, refuse)
	}
	t.Logf("model=%s provider=%s quoted_usd=%.8f", model, quote.Provider, *quote.EstimatedUSD)
	if quoteOnly {
		if posts.Load() != 0 {
			t.Fatal("Get price attempted to generate an image")
		}
		return
	}
	raw, refuse = w.call(appwire.MethodChatPictureAsk, appwire.ChatPictureAskParams{
		Agent: a.ID, QuoteID: quote.ID, ClientID: "gd6-one-live-image",
	})
	var asked appwire.ChatPictureAskResult
	if err := json.Unmarshal(raw, &asked); refuse != nil || err != nil || asked.RequestID == "" {
		t.Fatalf("quote was refused: %v", refuse)
	}
	pos := rec.waitFor(t, 3*time.Minute, func(name string, data any) bool {
		entry, ok := data.(appwire.EntryAdded)
		return name == appwire.EventEntryAdded && ok && entry.Entry.Picture != nil &&
			entry.Entry.Picture.RequestID == asked.RequestID && entry.Entry.Picture.State != appwire.ChatPictureAccepted
	})
	rec.mu.Lock()
	entry := rec.data[pos].(appwire.EntryAdded).Entry
	rec.mu.Unlock()
	receipt := entry.Picture
	if receipt.ActualUSD != nil {
		t.Logf("model=%s provider=%s actual_usd=%.8f state=%s", receipt.Model, receipt.Provider, *receipt.ActualUSD, receipt.State)
	}
	if receipt.State != appwire.ChatPictureFinished || receipt.ActualUSD == nil ||
		*receipt.ActualUSD > *quote.EstimatedUSD || len(entry.Attachments) != 1 || posts.Load() != 1 {
		t.Fatalf("image check state=%s charged=%t attachments=%d POSTs=%d", receipt.State, receipt.ActualUSD != nil, len(entry.Attachments), posts.Load())
	}
}
