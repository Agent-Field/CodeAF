package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
)

// ChatStartPayload keeps the flat request layout without the appwire
// decoder, which correctly refuses the transport-only file payload.
type ChatStartPayload appwire.ChatStartParams

type appChatStartTransfer struct {
	ChatStartPayload
	Files        []remote.WireFile `json:"uploaded_files,omitempty"`
	QuoteCeiling bool              `json:"quote_ceiling,omitempty"`
}

const chatStartFileBytes = 32 << 10

func decodeChatStartTransfer(raw []byte, into *appChatStartTransfer) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return err
	}
	if err := d.Decode(new(json.RawMessage)); err != io.EOF {
		return appwire.Errorf(appwire.CodeBadParams, "invalid chat start request")
	}
	return nil
}

// chatStartTransfer uploads the picked file bytes and never tells the holder
// the originating machine's path.
func (b *appBackend) chatStartTransfer(p appwire.ChatStartParams) (appChatStartTransfer, error) {
	p.Attachments = slices.Clone(p.Attachments)
	out := appChatStartTransfer{ChatStartPayload: ChatStartPayload(p), QuoteCeiling: true}
	left := chatStartFileBytes
	for i, source := range p.Attachments {
		if source.Kind != appwire.AttachFile {
			continue
		}
		if !filepath.IsAbs(source.Path) {
			return appChatStartTransfer{}, appwire.Errorf(appwire.CodeBadParams, "a remote file attachment needs a picked absolute path")
		}
		path := filepath.Clean(source.Path)
		name := filepath.Base(path)
		if err := remote.CheckAttachmentName(name); err != nil {
			return appChatStartTransfer{}, appwire.Errorf(appwire.CodeBadParams, "invalid attachment name")
		}
		data, reason := appReadContained(filepath.Dir(path), name, int64(left))
		if reason == "too_large" {
			return appChatStartTransfer{}, appwire.Errorf(appwire.CodeTooLarge, "remote chat starts carry at most 32 KiB of files")
		}
		if reason != "" {
			return appChatStartTransfer{}, appwire.Errorf(appwire.CodeBadParams, "the picked attachment is not a readable regular file")
		}
		left -= len(data)
		out.Attachments[i] = appwire.AttachSource{Kind: appwire.AttachFile, Path: name}
		out.Files = append(out.Files, remote.WireFile{Name: name, Bytes: data})
	}
	return out, nil
}

func (b *appBackend) chatStartFolder(folder string) (string, error) {
	if folder == "" {
		return "", nil
	}
	resolved, err := b.createWorkspace(folder)
	if err != nil {
		return "", appwire.Errorf(appwire.CodeBadParams, "the destination folder is unavailable")
	}
	return appCanonical(resolved), nil
}

// checkChatStartAttachments refuses any holder-local file path. Each file
// slot must have a corresponding upload. Estimate a token per byte held or
// passed through as first-turn context.
func checkChatStartAttachments(sources []appwire.AttachSource, files []remote.WireFile) (int, error) {
	var bytes, fileBytes, i int
	for _, source := range sources {
		switch source.Kind {
		case appwire.AttachFile:
			if i >= len(files) || files[i].Name != source.Path || remote.CheckAttachmentName(source.Path) != nil {
				return 0, appwire.Errorf(appwire.CodeBadParams, "a remote file attachment must be uploaded")
			}
			fileBytes += len(files[i].Bytes)
			bytes += len(source.Path) + len(files[i].Bytes) + 256
			i++
		case appwire.AttachLink:
			bytes += len(source.URL) + 32
		case appwire.AttachPaste:
			bytes += len(source.Text) + 32
		}
	}
	if i != len(files) {
		return 0, appwire.Errorf(appwire.CodeBadParams, "unexpected remote file upload")
	}
	if fileBytes > chatStartFileBytes {
		return 0, appwire.Errorf(appwire.CodeTooLarge, "remote chat starts carry at most 32 KiB of files")
	}
	return bytes, nil
}

func (b *appBackend) createRemoteChat(ask appwire.CreateAsk, files []remote.WireFile, quote *provider.QuoteBudget) (appwire.Agent, error) {
	sources := ask.Attachments
	if len(files) > 0 {
		ask.Attachments = nil
	}
	prep, err := b.prepareCreate(ask)
	if err != nil {
		return appwire.Agent{}, err
	}
	prep.firstQuote = quote
	if len(files) == 0 {
		return b.commitCreate(prep, "")
	}
	// Validate the non-file attachments before allocating a conversation.
	kept := make([]appAttach, len(sources))
	for i, source := range sources {
		if source.Kind == appwire.AttachFile {
			continue
		}
		kept[i], err = b.prepareAttach(prep.resolved, nil, appwire.Attachment{Kind: source.Kind, URL: source.URL}, source.Text, true)
		if err != nil {
			return appwire.Agent{}, err
		}
	}
	transcript, err := b.mint(prep.resolved)
	if err != nil {
		return appwire.Agent{}, appEngineError(err)
	}
	place := session.Place{Dir: session.DirOf(transcript), Workspace: prep.resolved, Owned: true}
	var written []string
	cleanup := func() {
		for _, path := range written {
			_ = os.Remove(path)
		}
		if len(written) > 0 {
			_ = os.Remove(filepath.Dir(written[0]))
		}
		b.takeBack(transcript)
	}
	fileIndex := 0
	for i, source := range sources {
		if source.Kind != appwire.AttachFile {
			continue
		}
		path, err := remote.KeepAttachment(place, prep.resolved, files[fileIndex])
		if err != nil {
			cleanup()
			return appwire.Agent{}, appEngineError(err)
		}
		written = append(written, path)
		kept[i], err = b.prepareAttach(prep.resolved, nil, appwire.Attachment{Kind: appwire.AttachFile, Path: path}, "", true)
		if err != nil {
			cleanup()
			return appwire.Agent{}, err
		}
		fileIndex++
	}
	prep.kept = kept
	agent, err := b.commitCreate(prep, transcript)
	if err != nil && agent.ID == "" {
		cleanup()
	}
	return agent, err
}
