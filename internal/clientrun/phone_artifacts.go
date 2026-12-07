package clientrun

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

const PhoneArtifactChunkBytes = 32 << 10

type PhoneArtifactChunk struct {
	Bytes   []byte `json:"bytes"`
	Version string `json:"version"`
	Total   int64  `json:"total"`
	Next    int64  `json:"next,omitempty"`
}

type phoneArtifactReader interface {
	ListDeliverables(appwire.DeliverablesQuery) (appwire.DeliverablesPage, error)
	ReadPhoneArtifact(agent, id, version string, offset int64) (PhoneArtifactChunk, error)
}

type phoneArtifactRow struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	Origin    string `json:"origin"`
	State     string `json:"state"`
	CreatedAt string `json:"created_at"`
	MIME      string `json:"mime,omitempty"`
	Version   string `json:"version,omitempty"`
	Size      *int64 `json:"size,omitempty"`
}

func (r *Runner) phoneArtifacts(raw json.RawMessage, held []string) (any, string) {
	var p struct {
		Chat    string `json:"chat"`
		ID      string `json:"id"`
		Version string `json:"version"`
		Cursor  string `json:"cursor"`
		Offset  int64  `json:"offset"`
		Limit   int    `json:"limit"`
	}
	if strictJSON(raw, &p) != nil || p.Chat == "" || len(p.Chat) > 240 || len(p.ID) > 240 || len(p.Version) > 240 ||
		len(p.Cursor) > 2048 || p.Offset < 0 || p.Limit < 0 || p.Limit > 20 ||
		p.ID == "" && (p.Version != "" || p.Offset != 0) || p.ID != "" && (p.Version == "" || p.Cursor != "" || p.Limit != 0) {
		return nil, "bad_call"
	}
	if !slices.Contains(held, p.Chat) {
		return nil, "not_holder"
	}
	reader, ok := r.cfg.Engine.(phoneArtifactReader)
	if !ok {
		return nil, "unavailable"
	}
	if p.ID != "" {
		chunk, err := reader.ReadPhoneArtifact(p.Chat, p.ID, p.Version, p.Offset)
		if err != nil {
			return nil, phoneArtifactError(err)
		}
		return struct {
			V int `json:"v"`
			PhoneArtifactChunk
		}{1, chunk}, ""
	}
	if p.Limit == 0 {
		p.Limit = 12
	}
	page, err := reader.ListDeliverables(appwire.DeliverablesQuery{Scope: "agent", Agent: p.Chat, Cursor: p.Cursor, Limit: p.Limit})
	if err != nil {
		return nil, phoneArtifactError(err)
	}
	rows := make([]phoneArtifactRow, 0, len(page.Deliverables))
	for _, asset := range page.Deliverables {
		if asset.Agent != p.Chat {
			continue
		}
		row := phoneArtifactRow{
			ID: asset.ID, Title: phonefeed.DisplayText(asset.Title, 240), Kind: asset.Kind, Origin: asset.Origin,
			State: asset.Live, CreatedAt: asset.Created, MIME: asset.MIME,
		}
		if asset.Live == "available" {
			row.Version, row.Size = asset.LiveVersion, asset.LiveBytes
		}
		rows = append(rows, row)
	}
	return map[string]any{"v": 1, "rows": rows, "next": page.Next, "incomplete": page.Incomplete}, ""
}

func phoneArtifactError(err error) string {
	var wire *appwire.Error
	if errors.As(err, &wire) {
		switch wire.Code {
		case appwire.CodeNotFound:
			return "not_found"
		case appwire.CodeConflict:
			return "cursor_reset"
		case appwire.CodeBadParams:
			return "bad_call"
		case appwire.CodeTooLarge:
			return "response_too_large"
		case appwire.CodeBusy:
			return "busy"
		}
	}
	return "failed"
}
