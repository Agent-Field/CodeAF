package clientrun

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phonehistory"
)

type phoneHistoryParams struct {
	ID     string `json:"id"`
	Before string `json:"before"`
	Anchor string `json:"anchor"`
	Turn   string `json:"turn"`
	Limit  int    `json:"limit"`
}

func (r *Runner) phoneHistory(listing directory.Listing, req clientproto.LiveRequest) (any, string) {
	var p phoneHistoryParams
	if strictJSON(req.Params, &p) != nil || p.ID == "" || len(p.Before) > 240 || len(p.Anchor) > 240 ||
		len(p.Turn) > 32 || p.Before != "" && (p.Anchor != "" || p.Turn != "") || p.Anchor != "" && p.Turn != "" {
		return nil, "bad_call"
	}
	limit, ok := phonehistory.Limit(p.Limit)
	if !ok || req.Method == "phone.history.index" && (p.Anchor != "" || p.Turn != "") {
		return nil, "bad_call"
	}
	if !slices.Contains(r.held(listing), p.ID) {
		return nil, "not_holder"
	}
	if req.Method == "phone.history" && p.Anchor == "" && p.Turn == "" {
		rows, more, err := r.cfg.Engine.Entries(p.ID, p.Before, limit)
		if err != nil {
			if p.Before != "" && isAppwireNotFound(err) {
				return nil, "anchor_missing"
			}
			return nil, phoneHistoryError(err)
		}
		entries := projectPhoneEntries(rows)
		page, _ := phonehistory.Entries(entries, "", "", "", limit)
		if more && len(entries) != 0 {
			page.Next = entries[0].ID
		}
		return page, ""
	}
	entries, err := r.allPhoneEntries(p.ID)
	if err != nil {
		return nil, phoneHistoryError(err)
	}
	if req.Method == "phone.history.index" {
		result, err := phonehistory.Turns(entries, p.Before, limit)
		return result, phoneHistoryError(err)
	}
	result, err := phonehistory.Entries(entries, p.Before, p.Anchor, p.Turn, limit)
	return result, phoneHistoryError(err)
}

func phoneHistoryError(err error) string {
	switch {
	case err == nil:
		return ""
	case err == phonehistory.ErrAnchor:
		return "anchor_missing"
	case isAppwireNotFound(err):
		return "not_holder"
	default:
		return "failed"
	}
}

func projectPhoneEntries(rows []appwire.Entry) []phonehistory.Entry {
	entries := make([]phonehistory.Entry, 0, len(rows))
	for _, row := range rows {
		var turn string
		if row.Turn != 0 {
			turn = strconv.FormatUint(row.Turn, 10)
		}
		entries = append(entries, phonehistory.Entry{ID: row.ID, Turn: turn, Kind: row.Kind, Author: row.Author,
			Text: row.Text, At: row.At, MessageID: row.ClientID, State: row.State})
	}
	return entries
}

func (r *Runner) allPhoneEntries(id string) ([]phonehistory.Entry, error) {
	var entries []phonehistory.Entry
	before := ""
	for {
		rows, more, err := r.cfg.Engine.Entries(id, before, 200)
		if err != nil {
			return nil, err
		}
		page := projectPhoneEntries(rows)
		slices.Reverse(page)
		entries = append(entries, page...)
		if !more {
			slices.Reverse(entries)
			return entries, nil
		}
		if len(rows) == 0 || rows[0].ID == "" || rows[0].ID == before {
			return nil, phonehistory.ErrAnchor
		}
		before = rows[0].ID
	}
}

func (r *Runner) searchPhoneHistory(listing directory.Listing, req clientproto.LiveRequest) (any, string) {
	var p struct {
		ID     string `json:"id"`
		Query  string `json:"query"`
		Cursor string `json:"cursor"`
		Limit  int    `json:"limit"`
	}
	if strictJSON(req.Params, &p) != nil || len(p.Query) > 256 || len(p.Cursor) > 500 {
		return nil, "bad_call"
	}
	query := strings.ToLower(strings.TrimSpace(p.Query))
	limit, ok := phonehistory.Limit(p.Limit)
	if !ok || query == "" {
		return nil, "bad_call"
	}
	ids := r.held(listing)
	if p.ID != "" {
		if !slices.Contains(ids, p.ID) {
			return nil, "not_holder"
		}
		ids = []string{p.ID}
	} else {
		ids = slices.Sorted(slices.Values(ids))
	}
	fingerprint := phonefeed.Revision([]string{query, p.ID})
	afterChat, afterEntry := "", ""
	if p.Cursor != "" {
		digest, tail, ok := strings.Cut(p.Cursor, "/")
		afterChat, afterEntry, _ = strings.Cut(tail, "/")
		if !ok || digest != fingerprint || afterChat == "" || afterEntry == "" {
			return nil, "cursor_reset"
		}
	}
	out := phonehistory.Search{V: phonehistory.Version, Hits: []phonehistory.Hit{}}
	for _, id := range ids {
		if id < afterChat {
			continue
		}
		before := ""
		if id == afterChat {
			before = afterEntry
		}
		for {
			rows, more, err := r.cfg.Engine.Entries(id, before, 200)
			if err != nil {
				return nil, phoneHistoryError(err)
			}
			for _, e := range slices.Backward(rows) {
				if e.Kind != appwire.EntryUser && e.Kind != appwire.EntryAnswer && e.Kind != appwire.EntrySteer {
					continue
				}
				excerpt, hit := phonehistory.Excerpt(e.Text, query)
				if !hit {
					continue
				}
				if len(out.Hits) == limit {
					last := out.Hits[limit-1]
					out.Next = fingerprint + "/" + last.Container + "/" + last.Anchor
					return out, ""
				}
				out.Hits = append(out.Hits, phonehistory.Hit{Kind: "message", ID: e.ID, Anchor: e.ID,
					Container: id, Author: e.Author, Excerpt: excerpt, At: e.At})
			}
			if !more {
				break
			}
			if len(rows) == 0 || rows[0].ID == "" || rows[0].ID == before {
				return nil, "anchor_missing"
			}
			before = rows[0].ID
		}
	}
	return out, ""
}
