package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/session"
)

func copyConversationLines(entries []appwire.Entry) ([]api.SharedConversationLine, error) {
	lines := make([]api.SharedConversationLine, 0, len(entries))
	for _, entry := range entries {
		if strings.TrimSpace(entry.Text) == "" || entry.Author == appwire.AuthorEngine {
			continue
		}
		var kind string
		switch entry.Kind {
		case appwire.EntryUser:
			kind = api.AgentEntryPerson
		case appwire.EntryAnswer, appwire.EntryUpdate:
			kind = api.AgentEntryAgent
		default:
			continue
		}
		line := api.SharedConversationLine{Kind: kind, Text: entry.Text}
		if !entry.At.IsZero() {
			line.At = entry.At.UTC().Format(time.RFC3339Nano)
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return nil, appwire.Errorf(appwire.CodeNotFound, "the conversation has no authored messages to copy")
	}
	return lines, nil
}

// localConversationCopy reads the current owner's saved transcript by its
// engine ID. A remote or hosted view does not authorize an export.
func (b *appBackend) localConversationCopy(id string) (string, []api.SharedConversationLine, error) {
	agent, err := b.findLocal(id)
	if err != nil {
		return "", nil, err
	}
	var transcript string
	var view appwire.Agent
	var remote bool
	b.locked(func() {
		view, transcript = agent.view, agent.transcript
		remote = agent.liveRemote != nil || agent.hosted != nil
	})
	b.dressChatLocation(&view)
	if remote || transcript == "" || (view.Location != nil && view.Location.Cell != "" && !view.Location.Here) {
		return "", nil, appwire.Errorf(appwire.CodeNotFound, "there is no owned local conversation with that ID")
	}
	meta, err := session.LoadMeta(session.DirOf(transcript))
	_, factoryOwned := readFactoryOwner(transcript)
	if err != nil || appAgentID(transcript) != id || meta.ID != id || factoryOwned {
		return "", nil, appwire.Errorf(appwire.CodeNotFound, "there is no owned local conversation with that ID")
	}
	var lines []api.SharedConversationLine
	err = appRecords.WithRecord(transcript, func(record session.Record) error {
		if record.Unreadable != "" {
			return appwire.Errorf(appwire.CodeConflict, "the complete local conversation could not be read")
		}
		entries, _ := appEntryShapes(id, appRecordItems(record), time.Time{}, nil)
		var err error
		lines, err = copyConversationLines(entries)
		if len(lines) > 200 {
			return appwire.Errorf(appwire.CodeTooLarge, "the conversation is too long to share in one request")
		}
		return err
	})
	if err != nil {
		return "", nil, err
	}
	return meta.Title, lines, nil
}

func (b *appBackend) OrgLocalConversationShare(ctx context.Context, connection, id, recipient string) (api.ConversationShare, error) {
	var out api.ConversationShare
	title, lines, err := b.localConversationCopy(id)
	if err != nil {
		return out, err
	}
	body, err := json.Marshal(api.LocalConversationShareNew{Recipient: recipient, Title: title, Entries: lines})
	if err != nil {
		return out, appEngineError(err)
	}
	if len(body) > 1<<20 {
		return out, appwire.Errorf(appwire.CodeTooLarge, "the conversation is too large to share as a copy")
	}
	err = b.FactoryOrgCall(ctx, connection, appwire.OrgRequest{
		Method: http.MethodPost, Path: "/v1/conversation-shares/local", RawBody: body, ContentType: "application/json",
	}, &out)
	if err == nil {
		b.noteLocalShare(connection, id, out)
	}
	return out, err
}
