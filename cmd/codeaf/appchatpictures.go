package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/session"
)

const (
	appPictureReferenceBytes = 10 << 20
	appPictureStyleBytes     = 16 << 10
	appPictureRenderTime     = 5 * time.Minute
)

type appChatPictureRenderer interface {
	ChatPictureModel(string) (string, error)
	AdmitChatPicture(string, float64) (func(*float64), error)
	RenderChatPicture(context.Context, session.ChatPictureRender) session.ChatPictureResult
}

type appChatPictureQuote struct {
	view        appwire.ChatPictureQuote
	input       appwire.ChatPictureQuoteParams
	epoch       string
	transcript  string
	revision    os.FileInfo
	inputDigest [32]byte
	chatLimit   provider.ChatImageLimit
}

func (b *appBackend) pictureOwner(id string) (*appAgent, func(), error) {
	if _, org, hosted := appwire.ParseHostedAgentID(id); hosted {
		return nil, nil, b.RefuseHostedAction(org)
	}
	return b.findCrewOwner(id)
}

func (b *appBackend) QuoteChatPicture(p appwire.ChatPictureQuoteParams) (appwire.ChatPictureQuote, error) {
	a, endRead, err := b.pictureOwner(p.Agent)
	if err != nil {
		return appwire.ChatPictureQuote{}, err
	}
	defer endRead()
	a.gate.Lock()
	defer a.gate.Unlock()
	live, transcript, err := b.pictureConversation(a)
	if err != nil {
		return appwire.ChatPictureQuote{}, err
	}
	if !appOwnsPictureStep(live, transcript, p.TaskID, p.StepID) {
		return appwire.ChatPictureQuote{}, appwire.Errorf(appwire.CodeBadParams, "choose a known step on a task in this chat")
	}
	rev, err := os.Stat(transcript)
	if err != nil {
		return appwire.ChatPictureQuote{}, appEngineError(err)
	}
	args, _, digest, err := b.pictureInputs(a, p, transcript, false)
	if err != nil {
		return appwire.ChatPictureQuote{}, err
	}
	model, err := live.conn.chatPictures.ChatPictureModel(appPictureWord(p.Model))
	if err != nil {
		return appwire.ChatPictureQuote{}, appwire.Errorf(appwire.CodeBadParams, "%s", err)
	}
	view := appwire.ChatPictureQuote{ID: rand.Text(), Model: model}
	maker, usd, chatLimit := b.quoteChatPicturePrice(model, p, args.Prompt)
	view.Provider, view.EstimatedUSD = maker, usd
	view.ExpiresAt = b.now().UTC().Add(appChatQuoteTTL)
	if live.pictureEpoch == "" {
		live.pictureEpoch = rand.Text()
	}
	quote := appChatPictureQuote{
		view: view, input: p, epoch: live.pictureEpoch, transcript: transcript, revision: rev, inputDigest: digest, chatLimit: chatLimit,
	}
	b.pictureMu.Lock()
	defer b.pictureMu.Unlock()
	for id, old := range b.pictureQuotes {
		if !b.now().Before(old.view.ExpiresAt) {
			delete(b.pictureQuotes, id)
		}
	}
	if len(b.pictureQuotes) >= appChatQuotesMax {
		return appwire.ChatPictureQuote{}, appwire.Errorf(appwire.CodeBusy, "too many picture estimates are open")
	}
	if b.pictureQuotes == nil {
		b.pictureQuotes = make(map[string]appChatPictureQuote)
	}
	b.pictureQuotes[view.ID] = quote
	return view, nil
}

func (b *appBackend) AskChatPicture(p appwire.ChatPictureAskParams) (appwire.ChatPictureAskResult, error) {
	var out appwire.ChatPictureAskResult
	a, endRead, err := b.pictureOwner(p.Agent)
	if err != nil {
		return out, err
	}
	defer func() {
		if endRead != nil {
			endRead()
		}
	}()
	a.gate.Lock()
	defer a.gate.Unlock()
	var transcript string
	var unavailable bool
	b.locked(func() {
		transcript = a.transcript
		unavailable = a.hosted != nil || a.liveRemote != nil || a.heldKeyboard != nil || b.closing
	})
	if unavailable {
		return out, appwire.Errorf(appwire.CodeConflict, "picture requests require the local chat owner")
	}
	if transcript == "" {
		return out, staleChatPicture()
	}
	entryID := fmt.Sprintf("picture:%x", sha256.Sum256([]byte(p.ClientID)))
	kept, err := b.readAppFooters(transcript)
	if err != nil {
		return out, appEngineError(err)
	}
	for _, f := range kept {
		if f.Entry.Picture == nil || f.Entry.ID != entryID {
			continue
		}
		if f.Entry.Agent != p.Agent || f.PictureQuote != p.QuoteID {
			return out, appwire.Errorf(appwire.CodeConflict, "this client_id already names a different picture")
		}
		return appwire.ChatPictureAskResult{RequestID: f.Entry.Picture.RequestID, EntryID: entryID}, nil
	}
	live, _, err := b.pictureConversation(a)
	if err != nil {
		return out, err
	}
	quote, ok := b.pictureQuote(p.QuoteID)
	if !ok || quote.epoch != live.pictureEpoch || quote.input.Agent != p.Agent || quote.transcript != transcript || !b.now().Before(quote.view.ExpiresAt) {
		return out, staleChatPicture()
	}
	if quote.view.EstimatedUSD == nil {
		return out, appwire.Errorf(appwire.CodeConflict, "choose an image route with a bounded price and get a new estimate")
	}
	if !quote.matchesRevision() {
		return out, staleChatPicture()
	}
	args, refs, digest, err := b.pictureInputs(a, quote.input, transcript, true)
	if err != nil || digest != quote.inputDigest {
		return out, staleChatPicture()
	}
	model, err := live.conn.chatPictures.ChatPictureModel(appPictureWord(quote.input.Model))
	if err != nil || model != quote.view.Model {
		return out, staleChatPicture()
	}
	maker, usd, chatLimit := b.quoteChatPicturePrice(model, quote.input, args.Prompt)
	if maker != quote.view.Provider || usd == nil || *usd != *quote.view.EstimatedUSD || chatLimit != quote.chatLimit || !b.now().Before(quote.view.ExpiresAt) {
		return out, staleChatPicture()
	}
	if _, _, err := b.pictureConversation(a); err != nil {
		return out, err
	}
	if !quote.matchesRevision() || !appOwnsPictureStep(live, transcript, quote.input.TaskID, quote.input.StepID) {
		return out, staleChatPicture()
	}
	release, err := live.conn.chatPictures.AdmitChatPicture(model, *usd)
	if err != nil {
		return out, appwire.Errorf(appwire.CodeConflict, "%s", err)
	}
	started := false
	defer func() {
		if !started {
			b.pictureRequestOver(a, live)
			release(nil)
		}
	}()
	receipt := appwire.ChatPictureReceipt{
		RequestID: rand.Text(), Model: model, Provider: maker, State: appwire.ChatPictureAccepted, EstimatedUSD: *usd,
		TaskID: quote.input.TaskID, StepID: quote.input.StepID,
	}
	entry := appwire.Entry{
		ID: entryID, Agent: p.Agent, Kind: appwire.EntryReceipt, At: b.now().UTC(),
		Text: quote.input.Prompt, ClientID: p.ClientID, Picture: &receipt,
	}
	b.locked(func() { a.pictureRequest = receipt.RequestID })
	if err := b.keepPictureEntry(transcript, entry, p.QuoteID); err != nil {
		return out, appEngineError(err)
	}
	b.discardPictureQuote(p.QuoteID)
	live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: entry})
	end := endRead
	endRead, started = nil, true
	guard.Go("app/chat-picture", func() {
		defer end()
		var actual *float64
		var terminalID string
		defer func() {
			release(actual)
			b.pictureRequestOver(a, live)
			if terminalID != "" {
				b.emitAppFooter(a, terminalID)
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), appPictureRenderTime)
		defer cancel()
		var overrun *provider.QuoteOverrun
		budget := &provider.QuoteBudget{ID: p.QuoteID, Model: model, USD: *usd,
			RecordOverrun: func(_ context.Context, event provider.QuoteOverrun) error {
				overrun = &event
				return nil
			}}
		ctx = provider.WithImageQuote(ctx, &provider.ImageQuote{
			Budget: budget, Endpoint: maker, Size: strings.TrimSpace(args.Size), Aspect: strings.TrimSpace(args.AspectRatio),
			OutputCount: args.N, InputCount: len(refs),
		})
		result := live.conn.chatPictures.RenderChatPicture(ctx, session.ChatPictureRender{
			ID: receipt.RequestID, Model: model, Endpoint: maker, Args: args, References: refs, ChatLimit: chatLimit,
			TaskID: receipt.TaskID, StepID: receipt.StepID,
		})
		actual = result.ActualUSD
		if overrun != nil {
			receipt.OverrunCeilingUSD = &overrun.CeilingUSD
		}
		terminalID = b.finishChatPicture(transcript, entry, receipt, result)
	})
	return appwire.ChatPictureAskResult{RequestID: receipt.RequestID, EntryID: entryID}, nil
}

func (b *appBackend) pictureQuote(token string) (appChatPictureQuote, bool) {
	b.pictureMu.Lock()
	defer b.pictureMu.Unlock()
	quote, ok := b.pictureQuotes[token]
	return quote, ok
}

func (b *appBackend) discardPictureQuote(token string) {
	b.pictureMu.Lock()
	defer b.pictureMu.Unlock()
	delete(b.pictureQuotes, token)
}

func (b *appBackend) pictureConversation(a *appAgent) (*appLive, string, error) {
	var live *appLive
	var transcript string
	var unavailable, busy bool
	b.locked(func() {
		live, transcript = a.live, a.transcript
		unavailable = a.hosted != nil || a.liveRemote != nil || a.heldKeyboard != nil || b.closing
		busy = a.pictureRequest != "" || live != nil && live.running
	})
	if unavailable {
		return nil, "", appwire.Errorf(appwire.CodeConflict, "picture requests require the local chat owner")
	}
	if live == nil || live.conn.chatPictures == nil || transcript == "" {
		return nil, "", appwire.Errorf(appwire.CodeConflict, "open this chat on its owning engine to send a picture")
	}
	if busy {
		return nil, "", appwire.Errorf(appwire.CodeBusy, "wait for the current chat work to finish")
	}
	if err := b.workAllowed(a); err != nil {
		return nil, "", err
	}
	return live, transcript, nil
}

func (q appChatPictureQuote) matchesRevision() bool {
	current, err := os.Stat(q.transcript)
	return err == nil && os.SameFile(q.revision, current) &&
		q.revision.Size() == current.Size() && q.revision.ModTime().Equal(current.ModTime())
}

func staleChatPicture() error {
	return appwire.Errorf(appwire.CodeConflict, "the chat picture estimate changed or expired; get a new estimate")
}

func appPictureWord(word *string) string {
	if word == nil {
		return ""
	}
	return *word
}

func (b *appBackend) chatPicturePrice(model string, p appwire.ChatPictureQuoteParams) (string, *float64) {
	ctx, cancel := context.WithTimeout(context.Background(), catalog.FetchTimeout)
	defer cancel()
	load := b.picturePrices
	if load == nil {
		load = b.openRouterPicturePrices
	}
	rows, err := load(ctx, model)
	if err != nil {
		return "", nil
	}
	// An endpoint with any unpublished or variable component cannot give a
	// bounded estimate for Send. Use the largest applicable flat rate when
	// the endpoint publishes several resolution tiers.
	type rates struct {
		output, input                float64
		hasOutput, hasInput, invalid bool
	}
	byMaker := make(map[string]rates)
	type priceKey struct{ provider, billable, variant string }
	seen := make(map[priceKey]bool, len(rows))
	for _, row := range rows {
		if row.Provider == "" {
			continue
		}
		r := byMaker[row.Provider]
		key := priceKey{row.Provider, row.Billable, row.Variant}
		r.invalid = r.invalid || seen[key]
		seen[key] = true
		switch row.Billable {
		case "image_output":
			// Keep every output component visible so an unrecognized
			// billable unit cannot slip past on a different tier.
			r.invalid = r.invalid || row.Unit != "image"
			if row.Variant == "" || !strings.HasSuffix(strings.ToUpper(p.Size), "K") || strings.EqualFold(row.Variant, p.Size) {
				r.output, r.hasOutput = max(r.output, row.USD), true
			}
		case "image_input":
			r.invalid = r.invalid || len(p.References) > 0 && row.Unit != "image"
			r.input, r.hasInput = max(r.input, row.USD), true
		default:
			r.invalid = true
		}
		byMaker[row.Provider] = r
	}
	var maker string
	var price float64
	for candidate, r := range byMaker {
		if r.invalid || !r.hasOutput || len(p.References) > 0 && !r.hasInput {
			continue
		}
		usd := r.output*float64(p.Variants) + r.input*float64(len(p.References))
		if usd < 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
			continue
		}
		if maker == "" || usd < price || usd == price && candidate < maker {
			maker, price = candidate, usd
		}
	}
	if maker == "" {
		return "", nil
	}
	return maker, &price
}

func (b *appBackend) openRouterPicturePrices(ctx context.Context, model string) ([]catalog.MediaPrice, error) {
	opts, err := b.pictureCatalogOptions()
	if err != nil {
		return nil, err
	}
	return catalog.ImageEndpointQuoteRates(ctx, opts, model)
}

func (b *appBackend) pictureCatalogOptions() (catalog.Options, error) {
	proc, err := b.process()
	if err != nil {
		return catalog.Options{}, err
	}
	settings := proc.launchSettings()
	client := settings.ClientConfig(settings.Model)
	return catalog.Options{
		BaseURL: client.BaseURL, APIKey: client.APIKey, Dir: settings.ProfileDir,
	}, nil
}

func (b *appBackend) pictureInputs(a *appAgent, p appwire.ChatPictureQuoteParams, transcript string, encode bool) (session.GenerateImageArgs, []provider.ImageReference, [32]byte, error) {
	args := session.GenerateImageArgs{Prompt: p.Prompt, N: p.Variants, AspectRatio: p.Aspect, Size: p.Size}
	hash := sha256.New()
	refs := make([]provider.ImageReference, 0, len(p.References))
	if p.Style == nil && len(p.References) == 0 {
		return args, refs, [32]byte{}, nil
	}
	var workspace string
	staged := make(map[string]appAttach, len(p.References)+1)
	b.locked(func() {
		workspace = a.view.Workspace
		for _, id := range p.References {
			staged[id] = a.attach[id]
		}
		if p.Style != nil {
			staged[*p.Style] = a.attach[*p.Style]
		}
	})
	if p.Style != nil {
		style := staged[*p.Style]
		words := []byte(style.content)
		if style.view.Kind == appwire.AttachFile {
			var err error
			words, err = appReadPictureInput(appAttachFull(workspace, style.view.Path), appPictureStyleBytes)
			if err != nil {
				return args, nil, [32]byte{}, err
			}
		}
		if len(words) > appPictureStyleBytes || !utf8.Valid(words) || strings.TrimSpace(string(words)) == "" ||
			style.view.Kind != appwire.AttachFile && style.view.Kind != appwire.AttachPaste {
			return args, nil, [32]byte{}, appwire.Errorf(appwire.CodeNotFound, "the style is not a readable text attachment in this chat")
		}
		styleDigest := sha256.Sum256(words)
		hash.Write(styleDigest[:])
		args.Prompt += "\n\nStyle direction:\n" + string(words)
	}
	var history map[string]appwire.Attachment
	for _, id := range p.References {
		attach := staged[id]
		path, expected := appPictureAttachmentFile(workspace, attach)
		if path == "" && attach.view.ID == "" {
			if history == nil {
				var err error
				history, err = b.pictureHistory(p.Agent, transcript)
				if err != nil {
					return args, nil, [32]byte{}, err
				}
			}
			if row := history[id]; row.Media != nil && row.Media.SHA256 != "" && row.Path != "" {
				path, expected = appAttachFull(workspace, row.Path), row.Media.SHA256
			}
		}
		if path == "" {
			return args, nil, [32]byte{}, appwire.Errorf(appwire.CodeNotFound, "a reference is not a readable image attachment in this chat")
		}
		data, err := appReadPictureInput(path, appPictureReferenceBytes)
		if err != nil {
			return args, nil, [32]byte{}, err
		}
		digest := sha256.Sum256(data)
		if expected != "" && expected != fmt.Sprintf("%x", digest) {
			return args, nil, [32]byte{}, staleChatPicture()
		}
		mime := http.DetectContentType(data)
		switch mime {
		case "image/png", "image/jpeg", "image/webp", "image/gif":
		default:
			return args, nil, [32]byte{}, appwire.Errorf(appwire.CodeBadParams, "picture references must be PNG, JPEG, WebP or GIF")
		}
		hash.Write(digest[:])
		if encode {
			url := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
			refs = append(refs, provider.NewImageReference(url))
		}
	}
	var digest [32]byte
	copy(digest[:], hash.Sum(nil))
	return args, refs, digest, nil
}

func appPictureAttachmentFile(workspace string, attach appAttach) (string, string) {
	if attach.reference != nil {
		if attach.reference.ranged {
			return "", ""
		}
		return attach.reference.copy.Path, attach.reference.copy.SHA256
	}
	if attach.view.Kind == appwire.AttachFile && attach.view.Path != "" {
		return appAttachFull(workspace, attach.view.Path), ""
	}
	return "", ""
}

func appReadPictureInput(path string, limit int64) ([]byte, error) {
	data, err := session.ReadChatPictureInput(path, limit)
	if err != nil {
		return nil, appwire.Errorf(appwire.CodeBadParams, "a picture input could not be read within its size limit")
	}
	return data, nil
}

func (b *appBackend) pictureHistory(agent, transcript string) (map[string]appwire.Attachment, error) {
	rows := make(map[string]appwire.Attachment)
	kept, err := b.readAppFooters(transcript)
	if err != nil {
		return nil, appEngineError(err)
	}
	if err := appRecords.WithRecord(transcript, func(record session.Record) error {
		items := appRecordItems(record)
		entries, from := appEntryShapes(agent, items, b.now(), nil)
		entries, _ = appInsertFooters(entries, from, kept, items)
		for _, entry := range entries {
			if entry.Agent != agent {
				continue
			}
			for _, attach := range entry.Attachments {
				if attach.ID != "" {
					rows[attach.ID] = attach
				}
			}
		}
		return nil
	}); err != nil {
		return nil, appEngineError(err)
	}
	return rows, nil
}

func (b *appBackend) keepPictureEntry(transcript string, entry appwire.Entry, quote string) error {
	return b.keepEntriesInTranscript(transcript, entry.Agent, []appwire.Entry{entry}, "", appKeptFooter{PictureQuote: quote})
}

func (b *appBackend) finishChatPicture(transcript string, accepted appwire.Entry, receipt appwire.ChatPictureReceipt, result session.ChatPictureResult) string {
	receipt.State, receipt.ActualUSD = appwire.ChatPictureFinished, result.ActualUSD
	entry := appwire.Entry{
		ID: accepted.ID + ":result", Agent: accepted.Agent, Ref: accepted.ID,
		Kind: appwire.EntryReceipt, At: b.now().UTC(), Text: "Picture request finished", Picture: &receipt,
	}
	if result.Failed {
		receipt.State = appwire.ChatPictureFailed
		entry.Text = "Picture request failed"
	}
	if receipt.OverrunCeilingUSD != nil {
		receipt.State = appwire.ChatPictureFailed
		entry.Text = provider.ErrQuoteOverrun.Error()
	}
	for _, f := range result.Files {
		entry.Attachments = append(entry.Attachments, appwire.Attachment{
			ID: f.ID, Kind: appwire.AttachFile, Path: f.Canonical, Title: filepath.Base(f.Canonical),
			Media: &appwire.AttachmentMedia{Mime: f.MIME, Bytes: &f.Bytes, Width: &f.Width, Height: &f.Height, SHA256: f.SHA256},
		})
	}
	if err := b.keepPictureEntry(transcript, entry, ""); err != nil {
		recordFinalSaveFailure(err)
		return ""
	}
	return entry.ID
}

// An interrupted acceptance remains replayable; a read does not claim the
// lost caller stopped the provider or that the provider charged nothing.
func appMarkInterruptedPictures(kept []appKeptFooter, active string) {
	terminal := make(map[string]bool)
	for _, footer := range kept {
		entry := footer.Entry
		if entry.Picture != nil && entry.Ref != "" {
			terminal[entry.Ref] = true
		}
	}
	for i := range kept {
		entry := &kept[i].Entry
		if receipt := entry.Picture; receipt != nil && receipt.State == appwire.ChatPictureAccepted &&
			receipt.RequestID != active && !terminal[entry.ID] {
			updated := *receipt
			updated.State = appwire.ChatPictureUnknown
			entry.Picture = &updated
		}
	}
}

// pictureRequestOver ends a's chat picture request and sends what was queued
// behind it (review round 5): a queued message refused busy by the request
// went back on the queue, and nothing else sent it until the next reply
// ended. The send runs on its own goroutine, because the request's own lane
// may still hold the conversation's gate.
func (b *appBackend) pictureRequestOver(a *appAgent, live *appLive) {
	b.locked(func() { a.pictureRequest = "" })
	if live == nil {
		return
	}
	guard.Go("app/picture-queued", func() { b.sendQueued(a, live) })
}
