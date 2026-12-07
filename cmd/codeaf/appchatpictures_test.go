package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/plandb"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestChatPicturesQuoteBindsAuthorizedInputsAndDelivery(t *testing.T) {
	_, workspace := wakeEnvironment(t, resolvedTempDir(t))
	reference := filepath.Join(workspace, "sample.png")
	body := writePNG(t, reference, 2, 2)
	cost := 0.031
	requests := make(chan provider.ImageRequest, 2)
	stub := &harnessScriptedMedia{
		onImage: func(r provider.ImageRequest) { requests <- r },
		imageReply: &provider.ImageResponse{Data: []provider.GeneratedImage{
			{Base64: base64.StdEncoding.EncodeToString(body), MediaType: "image/png"},
		}, Usage: &ai.Usage{Cost: &cost}},
	}
	b, w, rec := newScopeWire(t)
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	previous := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = previous })
	var clockShift atomic.Int64
	b.now = func() time.Time { return time.Now().Add(time.Duration(clockShift.Load())) }
	b.open = func(ask appOpenAsk) (*appConn, error) {
		return appOpenAssembled(remote.Hello{Workspace: ask.Workspace, Session: ask.Transcript}, func(remote.Hello) (*remote.Engine, error) {
			cfg := v3TestConfig(ask.Workspace, session.Place{Dir: filepath.Dir(ask.Transcript)})
			cfg.SessionFile = ask.Transcript
			cfg.Media = stub
			cfg.ArtifactsIndex = index
			cfg.MediaAdmission = func(kind, model string) session.MediaAdmission {
				if kind != "image" || model != "" && model != "stub/drawing" {
					return session.MediaAdmission{Message: "choose a compatible image model"}
				}
				return session.MediaAdmission{Model: "stub/drawing"}
			}
			a, err := session.New(cfg)
			return &remote.Engine{Agent: a, SessionFile: ask.Transcript, Workspace: ask.Workspace}, err
		})
	}
	var repriced, unpriced atomic.Bool
	b.picturePrices = func(_ context.Context, model string) ([]catalog.MediaPrice, error) {
		output := 0.03
		if repriced.Load() {
			output = 0.04
		}
		if unpriced.Load() {
			return []catalog.MediaPrice{{Provider: "stub-maker", Billable: "image_output", Unit: "token", USD: output}}, nil
		}
		return []catalog.MediaPrice{
			{Provider: "stub-maker", Billable: "image_output", Unit: "image", Variant: "1k", USD: output},
			{Provider: "stub-maker", Billable: "image_output", Unit: "image", Variant: "2k", USD: 0.18},
			{Provider: "stub-maker", Billable: "image_input", Unit: "image", USD: 0.01},
		}, nil
	}
	a, err := mustCreate(t, b, appwire.CreateAsk{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	other, err := mustCreate(t, b, appwire.CreateAsk{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	attach, err := b.AddAttachment(a.ID, appwire.Attachment{Kind: appwire.AttachFile, Path: reference}, "")
	if err != nil {
		t.Fatal(err)
	}
	stylePath := filepath.Join(workspace, "brand.txt")
	if err := os.WriteFile(stylePath, []byte("Use blue ink."), 0o600); err != nil {
		t.Fatal(err)
	}
	style, err := b.AddAttachment(a.ID, appwire.Attachment{Kind: appwire.AttachFile, Path: stylePath}, "")
	if err != nil {
		t.Fatal(err)
	}
	params := appwire.ChatPictureQuoteParams{Agent: a.ID, Prompt: "A lighthouse", Style: &style.ID, Variants: 1, Aspect: "1:1", Size: "1K", References: []string{attach.ID}}
	quote := func() appwire.ChatPictureQuote {
		t.Helper()
		raw, refusal := w.call(appwire.FeatureChatPictures, params)
		if refusal != nil {
			t.Fatal(refusal)
		}
		var q appwire.ChatPictureQuote
		if err := json.Unmarshal(raw, &q); err != nil || q.ID == "" || q.Model != "stub/drawing" || q.Provider != "stub-maker" ||
			q.EstimatedUSD == nil || *q.EstimatedUSD != 0.04 || q.ExpiresAt.IsZero() {
			t.Fatalf("quote = %s, %v", raw, err)
		}
		return q
	}
	ask := func(chat, token, client string, want string) appwire.ChatPictureAskResult {
		t.Helper()
		raw, refusal := w.call(appwire.MethodChatPictureAsk, appwire.ChatPictureAskParams{Agent: chat, QuoteID: token, ClientID: client})
		if want != "" {
			if refusal == nil || refusal.Code != want {
				t.Fatalf("ask = %s, %v, want %q", raw, refusal, want)
			}
			return appwire.ChatPictureAskResult{}
		}
		var out appwire.ChatPictureAskResult
		if refusal != nil {
			t.Fatal(refusal)
		}
		if err := json.Unmarshal(raw, &out); err != nil || out.EntryID == "" || out.RequestID == "" {
			t.Fatalf("ask = %s, %v", raw, err)
		}
		return out
	}
	params.Agent = other.ID
	if _, e := w.call(appwire.FeatureChatPictures, params); e == nil || e.Code != appwire.CodeNotFound {
		t.Fatalf("other chat read the quote inputs: %v", e)
	}
	params.Agent = a.ID
	q := quote()
	ask(other.ID, q.ID, "other", appwire.CodeConflict)
	if err := os.WriteFile(stylePath, []byte("Use red ink."), 0o600); err != nil {
		t.Fatal(err)
	}
	ask(a.ID, q.ID, "changed-style", appwire.CodeConflict)

	q = quote()
	repriced.Store(true)
	ask(a.ID, q.ID, "changed-price", appwire.CodeConflict)
	repriced.Store(false)

	q = quote()
	clockShift.Store(int64(3 * time.Minute))
	ask(a.ID, q.ID, "expired", appwire.CodeConflict)
	clockShift.Store(0)

	q = quote()
	chat, err := b.find(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	changed := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(chat.transcript, changed, changed); err != nil {
		t.Fatal(err)
	}
	ask(a.ID, q.ID, "changed-chat", appwire.CodeConflict)

	unpriced.Store(true)
	raw, refusal := w.call(appwire.FeatureChatPictures, params)
	var unbounded appwire.ChatPictureQuote
	if err := json.Unmarshal(raw, &unbounded); refusal != nil || err != nil || unbounded.ID == "" || unbounded.EstimatedUSD != nil {
		t.Fatalf("unpriced quote = %s, %v, %v", raw, refusal, err)
	}
	ask(a.ID, unbounded.ID, "unpriced", appwire.CodeConflict)
	unpriced.Store(false)

	q = quote()
	var budget interface{ SetSpendRail(float64) error }
	b.locked(func() { budget = chat.live.conn.Conv.(interface{ SetSpendRail(float64) error }) })
	if err := budget.SetSpendRail(0.02); err != nil {
		t.Fatal(err)
	}
	ask(a.ID, q.ID, "above-conversation-limit", appwire.CodeConflict)
	if err := budget.SetSpendRail(0); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEAF_DAILY_BUDGET", "0.02")
	ask(a.ID, q.ID, "above-daily-limit", appwire.CodeConflict)
	t.Setenv("CODEAF_DAILY_BUDGET", "")
	select {
	case got := <-requests:
		t.Fatalf("a refusal reached the provider: %+v", got)
	default:
	}

	place := session.Place{Dir: session.DirOf(chat.transcript), Owned: true}
	if err := os.MkdirAll(filepath.Dir(place.Tasks()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(place.Tasks(), []byte(`{"type":"tasks","version":1,"seq":31,"runs":[{"id":31,"title":"Review launch","report":"Copy the full prompt, this is not the title.","state":"done","planTask":"t-31"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	trajectory := filepath.Join(plandb.TaskDir(place.Dir, "31"), "trajectory.jsonl")
	if err := os.MkdirAll(filepath.Dir(trajectory), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trajectory, []byte(`{"kind":"step","step":1,"tool":"share_deliverable","command":"{\"operation_id\":\"share-lantern-default-1\",\"paths\":[\"lantern-default.jpg\"]}"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	params.TaskID, params.StepID = other.ID+":31", "trajectory:1"
	if _, refusal := w.call(appwire.FeatureChatPictures, params); refusal == nil || refusal.Code != appwire.CodeBadParams {
		t.Fatalf("foreign task quote = %v", refusal)
	}
	params.TaskID = a.ID + ":31"

	q = quote()
	result := ask(a.ID, q.ID, "client", "")
	select {
	case request := <-requests:
		if request.Model != q.Model || request.Resolution != "1K" || request.Size != "" || request.AspectRatio != "1:1" ||
			request.N != 1 || !strings.Contains(request.Prompt, "Use red ink.") || len(request.InputReferences) != 1 {
			t.Fatalf("provider request = %+v", request)
		}
		raw, err := json.Marshal(request.Provider)
		if err != nil || string(raw) != `{"only":["stub-maker"],"allow_fallbacks":false,"require_parameters":true}` {
			t.Fatalf("provider routing = %s, %v", raw, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no image request")
	}
	rec.waitFor(t, 10*time.Second, func(name string, data any) bool {
		event, ok := data.(appwire.RenderChanged)
		return name == appwire.EventRenderChanged && ok && event.Agent == a.ID &&
			event.Render.Call == result.RequestID && event.Render.State == "running"
	})
	rec.waitFor(t, 10*time.Second, func(name string, data any) bool {
		row, ok := data.(appwire.EntryAdded)
		return name == appwire.EventEntryAdded && ok && row.Entry.Picture != nil &&
			row.Entry.Picture.RequestID == result.RequestID && row.Entry.Picture.State == appwire.ChatPictureFinished
	})
	if again := ask(a.ID, q.ID, "client", ""); again != result {
		t.Fatalf("replay = %+v, want %+v", again, result)
	}
	ask(a.ID, q.ID, "another-client", appwire.CodeConflict)
	orphan := appwire.Entry{
		ID: "picture:interrupted", Agent: a.ID, At: time.Now(), Kind: appwire.EntryReceipt,
		Picture: &appwire.ChatPictureReceipt{RequestID: "interrupted", State: appwire.ChatPictureAccepted},
	}
	if err := b.keepPictureEntry(chat.transcript, orphan, "interrupted-quote"); err != nil {
		t.Fatal(err)
	}
	raw, refusal = w.call("agents.entries", map[string]any{"id": a.ID})
	if refusal != nil {
		t.Fatal(refusal)
	}
	var page appwire.EntriesResult
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	var unknown, finished bool
	for _, row := range page.Entries {
		if row.ID == orphan.ID && row.Picture != nil && row.Picture.State == appwire.ChatPictureUnknown {
			unknown = true
		}
		if row.Ref == result.EntryID && row.Picture != nil && row.Picture.ActualUSD != nil &&
			*row.Picture.ActualUSD == cost && row.Picture.TaskID == params.TaskID && row.Picture.StepID == params.StepID && len(row.Attachments) == 1 && row.Attachments[0].Media.SHA256 != "" {
			finished = true
		}
	}
	media, err := b.ListMedia(a.ID, "", 10)
	if err != nil || len(media.Sources) != 1 {
		t.Fatalf("generated media = %+v, %v", media, err)
	}
	image := media.Sources[0]
	if image.TaskID != params.TaskID || image.StepID != params.StepID || image.StepOrdinal != 1 || image.StepCount != 1 {
		t.Fatalf("generated media attribution = %+v", image)
	}
	got, err := b.GetMedia(a.ID, image.ID)
	if err != nil || got.TaskTitle != "Review launch" || got.StepTitle != "Share deliverable" || got.StepOrdinal != 1 || got.StepCount != 1 {
		t.Fatalf("compact media labels = title %q, step %q, %d of %d, %v", got.TaskTitle, got.StepTitle, got.StepOrdinal, got.StepCount, err)
	}

	if !finished || !unknown {
		t.Fatalf("originating chat receipts miss a charged attachment or interruption: %s", raw)
	}
}
