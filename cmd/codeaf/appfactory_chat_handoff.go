package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/filelock"
	"github.com/Agent-Field/codeaf/internal/fsreplace"
)

func (b *appBackend) FactoryChatHandoff(ctx context.Context, id string, p appwire.FactoryJobCreateParams) (appwire.FactoryJobActed, error) {
	var out appwire.FactoryJobActed
	var claim string
	var digest [32]byte
	if p.Start == "now" {
		h := b.factoryHub()
		intent, err := json.Marshal(struct {
			Agent string
			Quote string
			Job   appwire.FactoryJobCreateParams
		}{id, p.HandoffQuote, p})
		if err != nil {
			return out, appEngineError(err)
		}
		digest = sha256.Sum256(intent)
		key := sha256.Sum256([]byte(p.Factory + "\x00" + p.ClientID))
		claim = filepath.Join(h.dir(), "chat-handoffs", fmt.Sprintf("%x", key))
		found, err := checkHandoffClaim(claim, digest)
		if err != nil {
			return out, err
		}
		if found {
			status, err := h.jobCreateStatus(ctx, appwire.FactoryJobCreateStatusParams{Factory: p.Factory, ClientID: p.ClientID})
			if err != nil {
				return out, err
			}
			switch status.State {
			case "created":
				return appwire.FactoryJobActed{Factory: status.Factory, Action: appwire.JobActCreate, Job: status.Job, ClientID: status.ClientID}, nil
			case "pending":
				return out, appwire.Errorf(appwire.CodeUncertain, "this handoff is still pending")
			}
		}
	}
	p, err := b.withChatHandoffCopy(id, p)
	if err != nil {
		return out, err
	}
	if claim != "" {
		if err := keepHandoffClaim(claim, digest); err != nil {
			return out, err
		}
	}
	return b.FactoryJobCreate(ctx, p)
}

// A claim stores only the digest of the person's input. On an exact retry the
// authenticated Factory's receipt can be read even when the saved chat changed.
func checkHandoffClaim(path string, digest [32]byte) (bool, error) {
	kept, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	case err != nil:
		return false, appEngineError(err)
	case !bytes.Equal(kept, digest[:]):
		return false, appwire.Errorf(appwire.CodeConflict, "this client_id already names a different chat handoff")
	}
	return true, nil
}

func keepHandoffClaim(path string, digest [32]byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return appEngineError(err)
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return appEngineError(err)
	}
	defer lock.Close()
	if err := filelock.Lock(lock, true, false); err != nil {
		return appEngineError(err)
	}
	if found, err := checkHandoffClaim(path, digest); found || err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "claim.*.new")
	if err != nil {
		return appEngineError(err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.Write(digest[:]); err != nil {
		return appEngineError(err)
	}
	if err := file.Sync(); err != nil {
		return appEngineError(err)
	}
	if err := file.Close(); err != nil {
		return appEngineError(err)
	}
	if err := fsreplace.Rename(file.Name(), path); err != nil {
		return appEngineError(err)
	}
	if err := fsreplace.SyncDir(dir); err != nil {
		return appEngineError(err)
	}
	return nil
}

func (b *appBackend) FactoryChatHandoffQuote(ctx context.Context, id string, p appwire.FactoryJobCreateParams) (api.ChatHandoffQuote, error) {
	var quote api.ChatHandoffQuote
	p, err := b.withChatHandoffCopy(id, p)
	if err != nil {
		return quote, err
	}
	h := b.factoryHub()
	var features api.Features
	if err := h.read(ctx, p.Factory, appFactoryFeaturesRoute, appFactorySmall, &features); err != nil {
		return quote, err
	}
	if !slices.Contains(features.Features, api.FeatureChatHandoffStart) {
		return quote, tooOldRefusal()
	}
	ctx = context.WithValue(ctx, factoryCreateClientID{}, p.ClientID)
	raw, err := h.post(ctx, p.Factory, api.ChatHandoffQuotePath, factoryCreateBody(p))
	if err != nil {
		return quote, err
	}
	if json.Unmarshal(raw, &quote) != nil || quote.ID == "" || quote.CapUSD <= 0 || quote.ExpiresAt.IsZero() {
		return api.ChatHandoffQuote{}, appwire.Errorf(appwire.CodeEngine, "the Factory did not return a readable handoff quote")
	}
	return quote, nil
}

func (b *appBackend) withChatHandoffCopy(id string, p appwire.FactoryJobCreateParams) (appwire.FactoryJobCreateParams, error) {
	var out appwire.FactoryJobCreateParams
	title, lines, err := b.localConversationCopy(id)
	if err != nil {
		return out, err
	}
	if strings.TrimSpace(title) == "" {
		return out, appwire.Errorf(appwire.CodeConflict, "name the conversation before handing it off")
	}
	var text strings.Builder
	if strings.TrimSpace(p.Text) != "" {
		text.WriteString(p.Text)
		text.WriteString("\n\n")
	}
	text.WriteString("Conversation context:\n")
	total := utf8.RuneCountInString(text.String())
	for _, line := range lines {
		total += len(line.Kind) + 4 + utf8.RuneCountInString(line.Text)
		if total > appwire.MaxFactoryJobText {
			return out, appwire.Errorf(appwire.CodeTooLarge, "the conversation exceeds the Factory job text limit")
		}
		text.WriteString("\n" + line.Kind + ": " + line.Text + "\n")
	}
	p.Text = text.String()
	p.Handoff = &factory.SourceRef{Kind: "agent", ID: id, Title: title}
	return p, nil
}
