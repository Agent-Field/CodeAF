package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/syncsetup"
)

const (
	appChatQuoteTTL    = 2 * time.Minute
	appChatQuotesMax   = 128
	appChatStartWithin = 12 * time.Second
	// Count tool schemas and system text conservatively. The real request is
	// counted again by the dispatcher after the conversation has opened.
	appChatStartContextBytes = 64 << 10
)

type appChatQuote struct {
	digest   [32]byte
	evidence [32]byte
	expires  time.Time
	usd      float64
	cell     string
	used     bool
}

type appChatStartReply struct {
	GrantsType *bool                   `json:"grants_type,omitempty"`
	Start      appwire.ChatStartResult `json:"start"`
	Error      *appwire.Error          `json:"error,omitempty"`
}

func init() {
	syncsetup.RemoteChatStart = func(ctx context.Context, home, device, local string, permitsType func() bool, raw []byte) []byte {
		ctx, cancel := context.WithTimeout(ctx, appChatStartWithin)
		defer cancel()
		var transfer appChatStartTransfer
		var reply appChatStartReply
		switch {
		case len(raw) == 0:
			grants := permitsType()
			reply.GrantsType = &grants
		case decodeChatStartTransfer(raw, &transfer) != nil || transfer.Destination != local:
			reply = appChatStartAnswer(appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeBadParams, "invalid chat start request"))
		case !permitsType():
			reply = appChatStartAnswer(appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeConflict, "the destination has not granted Type to this computer"))
		default:
			if b := appClientToolsBackend.Load(); b != nil && filepath.Clean(b.relayHome()) == filepath.Clean(home) {
				got, err := b.acceptChatStart(ctx, device, appwire.ChatStartParams(transfer.ChatStartPayload), permitsType, transfer.Files...)
				reply = appChatStartAnswer(got, err)
			} else {
				got, err := forwardLocalChatStart(ctx, home, device, transfer)
				if err != nil {
					reply = appChatStartAnswer(appwire.ChatStartResult{}, err)
				} else {
					reply = got
				}
			}
		}
		out, _ := json.Marshal(reply)
		return out
	}
}

func appChatStartAnswer(got appwire.ChatStartResult, err error) appChatStartReply {
	reply := appChatStartReply{Start: got}
	if err == nil {
		return reply
	}
	var wire *appwire.Error
	// Filesystem errors and private error detail stay on the destination.
	if !errors.As(err, &wire) || wire.Code == appwire.CodeEngine {
		wire = &appwire.Error{Code: appwire.CodeEngine, Message: "the destination could not start the chat"}
	}
	reply.Error = &appwire.Error{Code: wire.Code, Message: wire.Message}
	return reply
}

func (b *appBackend) ChatsStartOffered() bool { return b.ChatsLiveOffered() }

func (b *appBackend) StartChat(p appwire.ChatStartParams) (appwire.ChatStartResult, error) {
	if err := appwire.CheckChatStart(p); err != nil {
		return appwire.ChatStartResult{}, err
	}
	if !b.ChatsStartOffered() {
		return appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeConflict, "remote control and pairing must be on")
	}
	s, err := syncOf()
	if err != nil {
		return appwire.ChatStartResult{}, appEngineError(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), appChatStartWithin)
	defer cancel()
	roster, err := s.Dir.List(ctx)
	if err != nil {
		return appwire.ChatStartResult{}, deviceError(err)
	}
	if row, ok := roster.Devices[p.Destination]; !ok || row.Revoked || p.Destination == s.Device.ID() {
		return appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeNotFound, "the destination must be another paired computer")
	}
	transfer, err := b.chatStartTransfer(p)
	if err != nil {
		return appwire.ChatStartResult{}, err
	}
	raw, err := json.Marshal(transfer)
	if err != nil || len(raw) > appChatStartLocalMax-1024 {
		return appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeTooLarge, "the remote chat request exceeds the paired request size")
	}
	got, err := appAskChatStart(ctx, s, p.Destination, raw)
	if err != nil {
		if p.Approval != "" {
			return appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeUncertain, "the destination did not confirm the start. Check chats.list or retry with the same approval")
		}
		return appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeUnreachable, "the destination could not be reached")
	}
	if got.Error != nil {
		return appwire.ChatStartResult{}, got.Error
	}
	if got.Start.Cell != "" {
		b.startChatFeed(s)
	}
	return got.Start, nil
}

func appAskChatStart(ctx context.Context, s *syncsetup.Sync, dest string, raw []byte) (appChatStartReply, error) {
	var got appChatStartReply
	answer, err := s.AskRemoteChatStart(ctx, dest, raw)
	if err == nil {
		err = json.Unmarshal(answer, &got)
	}
	return got, err
}

// readOutgoingType probes only online, nonremoved peers. Unknown grants stay
// absent and the result is advisory. The destination reads its own permit
// again when asked to quote or start a chat.
func readOutgoingType(ctx context.Context, s *syncsetup.Sync, rows []appwire.Device) {
	jobs := make(chan int, len(rows))
	for i, row := range rows {
		if !row.Self && !row.Removed && row.Online != nil && *row.Online {
			jobs <- i
		}
	}
	close(jobs)
	var wg sync.WaitGroup
	for range min(4, len(jobs)) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				if got, err := appAskChatStart(ctx, s, rows[i].ID, nil); err == nil {
					rows[i].GrantsType = got.GrantsType
				}
			}
		})
	}
	wg.Wait()
}

func (b *appBackend) acceptChatStart(ctx context.Context, device string, p appwire.ChatStartParams, permitsType func() bool, files ...remote.WireFile) (appwire.ChatStartResult, error) {
	if err := appwire.CheckChatStart(p); err != nil {
		return appwire.ChatStartResult{}, err
	}
	if !permitsType() {
		return appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeConflict, "the destination has not granted Type to this computer")
	}
	folder, err := b.chatStartFolder(p.Folder)
	if err != nil {
		return appwire.ChatStartResult{}, err
	}
	p.Folder = folder
	contextBytes, err := checkChatStartAttachments(p.Attachments, files)
	if err != nil {
		return appwire.ChatStartResult{}, err
	}
	contextBytes += len(folder)
	if p.Approval == "" {
		return b.quoteChatStart(ctx, device, p, contextBytes, files)
	}

	token := p.Approval
	p.Approval = ""
	quote, err := b.takeChatStartQuote(token, chatStartDigest(device, p, files...))
	if err != nil {
		return appwire.ChatStartResult{}, err
	}
	if quote.cell != "" {
		return appwire.ChatStartResult{Cell: quote.cell}, nil
	}

	usd, rates, err := b.chatStartPrice(ctx, p, contextBytes)
	if err != nil {
		return appwire.ChatStartResult{}, err
	}
	if usd > quote.usd {
		return appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeConflict, "the model price changed. Get a new estimate")
	}

	firstQuote := &provider.QuoteBudget{
		ID: token, Model: p.Model, USD: quote.usd,
		PromptPerMillion: rates.Prompt * 1e6, CompletionPerMillion: rates.Output * 1e6,
	}
	// The destination keeps its configured approval policy.
	if !permitsType() || ctx.Err() != nil {
		return appwire.ChatStartResult{}, appwire.Errorf(appwire.CodeConflict, "the destination cannot accept this start now")
	}
	agent, err := b.createRemoteChat(appwire.CreateAsk{
		Workspace: folder, Attachments: p.Attachments,
		Model:    p.Model,
		Text:     p.Text,
		ClientID: token,
		BeforeStart: func(a appwire.Agent) error {
			if !permitsType() {
				return appwire.Errorf(appwire.CodeConflict, "the destination stopped granting Type")
			}
			if err := b.leaseClientChat(ctx, a); err != nil {
				return err
			}
			if !permitsType() {
				return appwire.Errorf(appwire.CodeConflict, "the destination stopped granting Type")
			}
			return ctx.Err()
		},
	}, files, firstQuote)
	if err != nil {
		return appwire.ChatStartResult{}, err
	}
	b.finishChatStartQuote(token, agent.ID)
	return appwire.ChatStartResult{Cell: agent.ID}, nil
}

// A used or expired approval never starts a second chat. A confirmed start
// can replay its cell for the remaining life of the approval.
func (b *appBackend) takeChatStartQuote(token string, digest [32]byte) (appChatQuote, error) {
	return b.takeChatQuote(token, digest, [32]byte{})
}

func (b *appBackend) takeChatQuote(token string, digest, evidence [32]byte) (appChatQuote, error) {
	b.chatStartMu.Lock()
	defer b.chatStartMu.Unlock()
	quote, ok := b.chatStartQuotes[token]
	switch {
	case !ok || quote.digest != digest || !b.now().Before(quote.expires):
		return appChatQuote{}, appwire.Errorf(appwire.CodeConflict, "get a new estimate for this message")
	case quote.used && quote.cell == "":
		return appChatQuote{}, appwire.Errorf(appwire.CodeUncertain, "this start is pending or could not be confirmed")
	case !quote.used && quote.evidence != evidence:
		return appChatQuote{}, appwire.Errorf(appwire.CodeConflict, "get a new estimate for this message")
	}
	quote.used = true
	b.chatStartQuotes[token] = quote
	return quote, nil
}

func (b *appBackend) finishChatStartQuote(token, cell string) {
	b.chatStartMu.Lock()
	defer b.chatStartMu.Unlock()
	if quote, ok := b.chatStartQuotes[token]; ok {
		quote.cell = cell
		b.chatStartQuotes[token] = quote
	}
}

// Keep the approval on the destination's own submit. A second attempt with
// the same id is refused even when the first request never reached the model.
func chatStartSubmitContext(quote *provider.QuoteBudget) func(context.Context, string) (context.Context, error) {
	if quote == nil {
		return nil
	}
	var used atomic.Bool
	return func(ctx context.Context, clientID string) (context.Context, error) {
		if clientID != quote.ID {
			return ctx, nil
		}
		if !used.CompareAndSwap(false, true) {
			return nil, appwire.Errorf(appwire.CodeConflict, "get a new estimate for this message")
		}
		return provider.WithQuoteBudget(ctx, quote), nil
	}
}

func chatStartDigest(device string, p appwire.ChatStartParams, files ...remote.WireFile) [32]byte {
	raw, _ := json.Marshal(appChatStartTransfer{ChatStartPayload: ChatStartPayload(p), Files: files})
	return sha256.Sum256(append(append([]byte(device), 0), raw...))
}

func (b *appBackend) chatStartPrice(ctx context.Context, p appwire.ChatStartParams, contextBytes int) (float64, catalog.TextRates, error) {
	rows, sources, err := b.modelRows()
	if err != nil {
		return 0, catalog.TextRates{}, err
	}
	i := slices.IndexFunc(rows, func(m appwire.Model) bool { return m.ID == p.Model })
	if i < 0 {
		return 0, catalog.TextRates{}, appwire.Errorf(appwire.CodeBadParams, "choose a model available on the destination")
	}
	service, wire := sources.For(p.Model)
	if service.Source.ID != modelsource.DefaultID || service.Address != config.DefaultBaseURL || wire != p.Model || !service.HasCredentials() {
		return 0, catalog.TextRates{}, appwire.Errorf(appwire.CodeConflict, "choose an OpenRouter model with an enforceable quote ceiling on the destination")
	}
	proc, err := b.process()
	if err != nil {
		return 0, catalog.TextRates{}, appEngineError(err)
	}
	// A floating alias lists no endpoints of its own; its target's carry the
	// rates, and the session that sends the turn prices it the same way.
	rates, err := catalog.TextEndpointRates(ctx, config.CatalogOptionsFor(service, service.Home), proc.Models.PricedID(wire))
	if err != nil {
		return 0, catalog.TextRates{}, appwire.Errorf(appwire.CodeConflict, "the destination cannot verify the model's endpoint prices")
	}
	model := rows[i]
	input, output := rates.Input*1e6, rates.Output*1e6
	model.PriceInPerM, model.PriceOutPerM = &input, &output
	// User text may tokenize at a byte per token, as attachments do.
	textBytes := len(p.Text) - len(p.Text)/4
	usd, err := appwire.EstimateChatStartUSD(model, p.Text, contextBytes+appChatStartContextBytes+textBytes)
	return usd, rates, err
}

func (b *appBackend) quoteChatStart(ctx context.Context, device string, p appwire.ChatStartParams, contextBytes int, files []remote.WireFile) (appwire.ChatStartResult, error) {
	usd, _, err := b.chatStartPrice(ctx, p, contextBytes)
	if err != nil {
		return appwire.ChatStartResult{}, err
	}
	estimate, err := b.keepChatQuote(chatStartDigest(device, p, files...), usd)
	return appwire.ChatStartResult{Estimate: estimate}, err
}

// keepChatQuote keeps an estimate of usd for the message digest names, for
// appChatQuoteTTL, and answers it with its one-use approval.
func (b *appBackend) keepChatQuote(digest [32]byte, usd float64) (*appwire.ChatStartEstimate, error) {
	return b.keepChatQuoteWithEvidence(digest, [32]byte{}, usd)
}

func (b *appBackend) keepChatQuoteWithEvidence(digest, evidence [32]byte, usd float64) (*appwire.ChatStartEstimate, error) {
	var entropy [16]byte
	_, _ = rand.Read(entropy[:])
	token := hex.EncodeToString(entropy[:])
	now := b.now()
	quote := appChatQuote{digest: digest, evidence: evidence, expires: now.Add(appChatQuoteTTL), usd: usd}

	b.chatStartMu.Lock()
	defer b.chatStartMu.Unlock()
	for key, old := range b.chatStartQuotes {
		if !now.Before(old.expires) {
			delete(b.chatStartQuotes, key)
		}
	}
	if len(b.chatStartQuotes) >= appChatQuotesMax {
		return nil, appwire.Errorf(appwire.CodeConflict, "too many pending chat estimates. Try again in two minutes")
	}
	if b.chatStartQuotes == nil {
		b.chatStartQuotes = make(map[string]appChatQuote)
	}
	b.chatStartQuotes[token] = quote
	return &appwire.ChatStartEstimate{USD: quote.usd, Approval: token, ExpiresAt: quote.expires}, nil
}
