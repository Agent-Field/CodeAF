package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestRemoteChatStartRechecksTypeAndBindsApprovalToTheOrigin(t *testing.T) {
	p := appwire.ChatStartParams{Destination: "dev_host", Text: "Say hello", Model: "test/model"}
	now := time.Now()
	b := &appBackend{now: func() time.Time { return now }, chatStartQuotes: map[string]appChatQuote{
		"approval": {digest: chatStartDigest("dev_origin", p), expires: now.Add(time.Minute), used: true, cell: "chat"},
	}}
	p.Approval = "approval"
	allow := func() bool { return true }
	result, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow)
	if err != nil || result.Cell != "chat" {
		t.Fatalf("replay = %+v, %v", result, err)
	}
	if _, err := b.acceptChatStart(t.Context(), "dev_other", p, allow); err == nil {
		t.Fatal("another paired device used the approval")
	}
	if _, err := b.acceptChatStart(t.Context(), "dev_origin", p, func() bool { return false }); err == nil {
		t.Fatal("a revoked Type grant still allowed the request")
	}
}

func TestRemoteChatStartApprovalBindsFolderAndUploadedBytes(t *testing.T) {
	folder := appCanonical(t.TempDir())
	p := appwire.ChatStartParams{
		Destination: "dev_host", Text: "Read the note", Model: "test/model", Folder: folder,
		Attachments: []appwire.AttachSource{{Kind: "file", Path: "note.txt"}},
	}
	original := remote.WireFile{Name: "note.txt", Bytes: []byte("approved note")}
	now := time.Now()
	b := &appBackend{now: func() time.Time { return now }, chatStartQuotes: map[string]appChatQuote{
		"approval": {digest: chatStartDigest("dev_origin", p, original), expires: now.Add(time.Minute), used: true, cell: "chat"},
	}}
	p.Approval = "approval"
	allow := func() bool { return true }
	changed := remote.WireFile{Name: original.Name, Bytes: []byte("different note")}
	if _, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow, changed); wireCode(err) != appwire.CodeConflict {
		t.Fatalf("changed file accepted: %v", err)
	}
	p.Folder = t.TempDir()
	if _, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow, original); wireCode(err) != appwire.CodeConflict {
		t.Fatalf("changed folder accepted: %v", err)
	}
	p.Folder = folder
	if _, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow); wireCode(err) != appwire.CodeBadParams {
		t.Fatalf("file name without a matching upload accepted: %v", err)
	}
	got, err := b.acceptChatStart(t.Context(), "dev_origin", p, allow, original)
	if err != nil || got.Cell != "chat" {
		t.Fatalf("replay = %+v, %v", got, err)
	}
}

func TestRemoteChatStartDoesNotSendThroughAnUncappedOpener(t *testing.T) {
	rec := newAppRecorder()
	conv := &fakeConversation{}
	b := newFakeBackend(rec, func(appOpenAsk) (*appConn, error) {
		return &appConn{Conv: conv, Workspace: t.TempDir(), Release: func() {}}, nil
	})
	t.Cleanup(func() { _ = b.Close() })
	agent, err := b.createRemoteChat(appwire.CreateAsk{
		Workspace: t.TempDir(), Model: "test/model", ClientID: "first-approval", Text: "Say hello",
	}, nil, &provider.QuoteBudget{ID: "first-approval", Model: "test/model", USD: .02})
	if err != nil {
		t.Fatal(err)
	}
	var done appwire.TurnDone
	rec.waitFor(t, 5*time.Second, func(event string, data any) bool {
		turn, ok := data.(appwire.TurnDone)
		if event != appwire.EventTurnDone || !ok || turn.Agent != agent.ID {
			return false
		}
		done = turn
		return true
	})
	if done.OK || !strings.Contains(done.Error, "enforceable quote ceiling") {
		t.Fatalf("old opener failed to refuse quoted start: %+v", done)
	}
	if _, err := b.Retry(agent.ID); err == nil {
		t.Fatal("quoted start offered an uncapped retry")
	}
	conv.mu.Lock()
	defer conv.mu.Unlock()
	if conv.submits != 0 {
		t.Fatalf("old opener took %d submissions", conv.submits)
	}
}

type quotedChatStartAgent struct {
	*session.Agent
	client *provider.Client
}

func (a *quotedChatStartAgent) SubmitComposed(ctx context.Context, msg session.Submission) (session.SubmissionReceipt, <-chan session.Event, error) {
	resp, err := a.client.CompleteWithMessages(ctx, []ai.Message{judgeMessage("user", msg.Text)}, ai.WithMaxTokens(2000))
	events := make(chan session.Event, 1)
	var usage session.Usage
	if resp != nil && resp.Usage != nil && resp.Usage.Cost != nil {
		usage.CostUSD = *resp.Usage.Cost
	}
	events <- session.Event{Kind: session.EventError, Err: err, Usage: usage}
	close(events)
	return session.SubmissionReceipt{MessageID: "fixture", Delivery: session.DeliveryText}, events, nil
}

func TestRemoteChatStartKeepsThePaidOverrunAcrossTheHolderLoop(t *testing.T) {
	var paid atomic.Int32
	// Keep both the pricing and model transport inside the fixture.
	client, err := provider.NewClient(provider.Config{
		Model: "test/model", APIKey: "test-key", BaseURL: config.DefaultBaseURL,
		HTTPClient: &http.Client{Transport: mediaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/api/v1/models/test/model/endpoints":
				return chatStartFixtureReply(`{"data":{"endpoints":[{"pricing":{"prompt":"0.000001","completion":"0.00001"}}]}}`), nil
			case "/api/v1/chat/completions":
				var got struct {
					MaxTokens int `json:"max_tokens"`
				}
				if err := json.NewDecoder(req.Body).Decode(&got); err != nil || got.MaxTokens != 116 {
					t.Errorf("paid call cap: %d, %v", got.MaxTokens, err)
				}
				paid.Add(1)
				return chatStartFixtureReply(`{"id":"quoted-fixture","model":"test/model","choices":[{"index":0,"message":{"role":"assistant","content":"unapproved"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"cost":0.01}}`), nil
			default:
				t.Errorf("unexpected provider path %s", req.URL.Path)
				return nil, errors.New("unexpected fixture request")
			}
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := newAppRecorder()
	stored := filepath.Join(t.TempDir(), "transcript.jsonl")
	b := newFakeBackend(rec, func(ask appOpenAsk) (*appConn, error) {
		agent, err := session.New(session.Config{
			Model: ask.Model, APIKey: "test-key", BaseURL: config.DefaultBaseURL,
			Workspace: ask.Workspace, SessionFile: stored, ProfileDir: t.TempDir(),
		})
		if err != nil {
			return nil, err
		}
		loop, err := remote.Loopback(remote.Hello{}, remote.Options{Boot: func(remote.Hello) (*remote.Engine, error) {
			return &remote.Engine{Agent: &quotedChatStartAgent{Agent: agent, client: client}, LocalSubmitContext: chatStartSubmitContext(ask.firstQuote)}, nil
		}})
		if err != nil {
			_ = agent.Close()
			return nil, err
		}
		return &appConn{Conv: loop.Client.Agent(), Workspace: ask.Workspace, Transcript: stored, firstQuote: ask.firstQuote, Release: func() { _ = loop.Close() }}, nil
	})
	b.mint = func(string, ...func(string) error) (string, error) { return stored, nil }
	t.Cleanup(func() { _ = b.Close() })

	quote := &provider.QuoteBudget{ID: "one-approved-start", Model: "test/model", USD: .001, PromptPerMillion: 1, CompletionPerMillion: 10}
	agent, err := b.createRemoteChat(appwire.CreateAsk{
		Workspace: t.TempDir(), Model: quote.Model, ClientID: quote.ID, Text: "Say hello",
	}, nil, quote)
	if err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, 5*time.Second, func(event string, data any) bool {
		done, ok := data.(appwire.TurnDone)
		if event != appwire.EventTurnDone || !ok || done.Agent != agent.ID {
			return false
		}
		if done.OK || done.ErrorKind != appwire.CodeQuoteOverrun || done.QuoteOverrun == nil ||
			done.QuoteOverrun.ActualUSD != .01 || done.QuoteOverrun.CeilingUSD != .00125 || done.Usage == nil || done.Usage.CostUSD != .01 {
			t.Fatalf("paid overrun did not reach the holder: %+v", done)
		}
		return true
	})
	if _, err := b.Retry(agent.ID); err == nil || paid.Load() != 1 {
		t.Fatalf("quoted start admitted an ordinary retry: %v, paid requests %d", err, paid.Load())
	}
}

func chatStartFixtureReply(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}
