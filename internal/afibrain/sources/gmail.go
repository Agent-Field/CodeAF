package sources

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
)

// GmailBaseURL is Gmail's API root.
const GmailBaseURL = "https://gmail.googleapis.com/gmail/v1"

// FirstPollMessages is how many recent inbox messages the first poll reads.
const FirstPollMessages = 50

// DefaultHistoryPages bounds one incremental poll; the rest waits for the next.
const DefaultHistoryPages = 20

// GmailSource polls one mailbox. The cursor is a Gmail historyId.
type GmailSource struct {
	Client  *http.Client // the Google connection's client
	BaseURL string       // GmailBaseURL when empty; tests point it at a fake
	Owner   string       // the mailbox's address, copied onto each signal
	// MaxHistoryPages bounds one poll (DefaultHistoryPages when zero).
	MaxHistoryPages int
}

// Name is the source name.
func (g *GmailSource) Name() string { return ab.SourceGmail }

func (g *GmailSource) base() string {
	if g.BaseURL != "" {
		return strings.TrimRight(g.BaseURL, "/")
	}
	return GmailBaseURL
}

// Poll reads mail added since cursor. The first poll (empty cursor) takes the
// mailbox's current historyId as its cursor and reads the latest inbox
// messages. A cursor Gmail no longer keeps (404) starts over the same way.
func (g *GmailSource) Poll(ctx context.Context, cursor string) ([]ab.Signal, string, error) {
	if cursor == "" {
		return g.full(ctx)
	}
	ids, next, err := g.history(ctx, cursor)
	if isStatus(err, http.StatusNotFound) {
		return g.full(ctx)
	}
	if err != nil {
		return nil, "", err
	}
	sigs, err := g.fetch(ctx, ids)
	if err != nil {
		return nil, "", err
	}
	return sigs, next, nil
}

func (g *GmailSource) full(ctx context.Context) ([]ab.Signal, string, error) {
	var profile struct {
		HistoryID string `json:"historyId"`
	}
	if err := getJSON(ctx, g.Client, g.base()+"/users/me/profile", "read mailbox", &profile); err != nil {
		return nil, "", err
	}
	q := url.Values{"labelIds": {"INBOX"}, "maxResults": {strconv.Itoa(FirstPollMessages)}}
	var listing struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := getJSON(ctx, g.Client, g.base()+"/users/me/messages?"+q.Encode(), "list mail", &listing); err != nil {
		return nil, "", err
	}
	ids := make([]string, 0, len(listing.Messages))
	for _, m := range listing.Messages {
		ids = append(ids, m.ID)
	}
	sigs, err := g.fetch(ctx, ids)
	if err != nil {
		return nil, "", err
	}
	return sigs, profile.HistoryID, nil
}

// history lists inbox messages added since start, across pages, each id
// once. When every page was read, the next cursor is the mailbox's historyId;
// when the page cap stopped the poll early, it is the last record read, so the
// unread pages come in the next poll rather than being skipped.
func (g *GmailSource) history(ctx context.Context, start string) ([]string, string, error) {
	var ids []string
	seen := map[string]bool{}
	pages := g.MaxHistoryPages
	if pages <= 0 {
		pages = DefaultHistoryPages
	}
	lastRecord, page := "", ""
	for n := 0; n < pages; n++ {
		q := url.Values{"startHistoryId": {start}, "historyTypes": {"messageAdded"}, "labelId": {"INBOX"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		var resp struct {
			History []struct {
				ID            string `json:"id"`
				MessagesAdded []struct {
					Message struct {
						ID string `json:"id"`
					} `json:"message"`
				} `json:"messagesAdded"`
			} `json:"history"`
			NextPageToken string `json:"nextPageToken"`
			HistoryID     string `json:"historyId"`
		}
		if err := getJSON(ctx, g.Client, g.base()+"/users/me/history?"+q.Encode(), "read mail history", &resp); err != nil {
			return nil, "", err
		}
		for _, h := range resp.History {
			if h.ID != "" {
				lastRecord = h.ID
			}
			for _, added := range h.MessagesAdded {
				if id := added.Message.ID; id != "" && !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		if resp.NextPageToken == "" {
			next := resp.HistoryID
			if next == "" {
				next = start
			}
			return ids, next, nil
		}
		page = resp.NextPageToken
	}
	if lastRecord == "" {
		lastRecord = start
	}
	return ids, lastRecord, nil
}

// fetch reads each message; one deleted since it was listed is skipped.
func (g *GmailSource) fetch(ctx context.Context, ids []string) ([]ab.Signal, error) {
	out := make([]ab.Signal, 0, len(ids))
	for _, id := range ids {
		var m gmailMessage
		err := getJSON(ctx, g.Client, g.base()+"/users/me/messages/"+url.PathEscape(id)+"?format=full", "read mail", &m)
		if isStatus(err, http.StatusNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, g.signal(m))
	}
	return out, nil
}

type gmailMessage struct {
	ID           string    `json:"id"`
	ThreadID     string    `json:"threadId"`
	HistoryID    string    `json:"historyId"`
	InternalDate string    `json:"internalDate"`
	LabelIDs     []string  `json:"labelIds"`
	Snippet      string    `json:"snippet"`
	Payload      gmailPart `json:"payload"`
}

type gmailPart struct {
	MimeType string `json:"mimeType"`
	Headers  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
	Body struct {
		Data string `json:"data"`
	} `json:"body"`
	Parts []gmailPart `json:"parts"`
}

func (p gmailPart) header(name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return strings.TrimSpace(h.Value)
		}
	}
	return ""
}

// plainText is the first text/plain part, decoded.
func (p gmailPart) plainText() (string, bool) {
	if strings.HasPrefix(strings.ToLower(p.MimeType), "text/plain") && p.Body.Data != "" {
		data, err := base64.URLEncoding.DecodeString(p.Body.Data)
		if err != nil {
			data, err = base64.RawURLEncoding.DecodeString(p.Body.Data)
		}
		if err == nil {
			return string(data), true
		}
	}
	for _, sub := range p.Parts {
		if text, ok := sub.plainText(); ok {
			return text, true
		}
	}
	return "", false
}

// copiedHeaders are the only mail headers a signal keeps.
var copiedHeaders = []string{triage.HeaderListUnsubscribe, triage.HeaderPrecedence}

func (g *GmailSource) signal(m gmailMessage) ab.Signal {
	sig := ab.Signal{
		Source: ab.SourceGmail, ExternalID: m.ID, Version: m.HistoryID, ThreadKey: m.ThreadID,
		Owner: g.Owner, Subject: m.Payload.header("Subject"), Headers: map[string]string{},
	}
	if ms, err := strconv.ParseInt(m.InternalDate, 10, 64); err == nil && ms > 0 {
		sig.OccurredAt = time.UnixMilli(ms).UTC()
	}
	for _, field := range []string{"From", "To", "Cc"} {
		sig.Actors = append(sig.Actors, addresses(m.Payload.header(field))...)
	}
	if body, ok := m.Payload.plainText(); ok {
		sig.Body = strings.TrimSpace(body)
	} else {
		sig.Body = m.Snippet
	}
	for _, name := range copiedHeaders {
		if v := m.Payload.header(name); v != "" {
			sig.Headers[name] = v
		}
	}
	if len(m.LabelIDs) > 0 {
		sig.Headers[triage.HeaderGmailLabels] = strings.Join(m.LabelIDs, ",")
	}
	from := "Gmail message"
	if len(sig.Actors) > 0 {
		from = "Mail from " + sig.Actors[0]
	}
	sig.Links = []ab.Link{{Label: from, Target: fmt.Sprintf("https://mail.google.com/mail/u/0/#all/%s", url.PathEscape(m.ID))}}
	return sig
}

// addresses reads a header's addresses, falling back to the raw text.
func addresses(field string) []string {
	if field == "" {
		return nil
	}
	list, err := mail.ParseAddressList(field)
	if err != nil {
		return []string{field}
	}
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, strings.ToLower(a.Address))
	}
	return out
}
