package sources

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// fakeGmail serves a synthetic mailbox.
type fakeGmail struct {
	mu        sync.Mutex
	requests  []string
	historyOK bool
}

func b64(s string) string { return base64.URLEncoding.EncodeToString([]byte(s)) }

func fakeMessage(id, thread, history, from, subject, body string, labels []string, headers map[string]string) map[string]any {
	hs := []map[string]string{{"name": "From", "value": from}, {"name": "To", "value": "Me <me@example.test>"}, {"name": "Subject", "value": subject}}
	for k, v := range headers {
		hs = append(hs, map[string]string{"name": k, "value": v})
	}
	return map[string]any{
		"id": id, "threadId": thread, "historyId": history, "internalDate": "1764579600000", "labelIds": labels,
		"snippet": "snippet of " + id,
		"payload": map[string]any{
			"mimeType": "multipart/alternative", "headers": hs,
			"parts": []map[string]any{
				{"mimeType": "text/html", "body": map[string]any{"data": b64("<p>html " + body + "</p>")}},
				{"mimeType": "text/plain", "body": map[string]any{"data": b64(body)}},
			},
		},
	}
}

func (f *fakeGmail) server(t *testing.T) *httptest.Server {
	messages := map[string]map[string]any{
		"m1": fakeMessage("m1", "t1", "480", "Air Desk <desk@air.example>", "Your flight AC342 is cancelled", "Rebooked on UA902.", []string{"INBOX"}, nil),
		"m2": fakeMessage("m2", "t2", "490", "Shop <news@shop.example>", "Weekly picks", "Deals inside.", []string{"INBOX", "CATEGORY_PROMOTIONS"},
			map[string]string{"List-Unsubscribe": "<mailto:u@shop.example>", "Precedence": "bulk", "X-Secret-Header": "nope"}),
		"m3": fakeMessage("m3", "t1", "590", "Air Desk <desk@air.example>", "Refund processed", "Refund of $412.00.", []string{"INBOX"}, nil),
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r.URL.Path+"?"+r.URL.RawQuery)
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "" {
			t.Error("the source set its own Authorization header")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/users/me/profile":
			fmt.Fprint(w, `{"emailAddress":"me@example.test","historyId":"500"}`)
		case r.URL.Path == "/users/me/messages":
			if r.URL.Query().Get("labelIds") != "INBOX" || r.URL.Query().Get("maxResults") != "50" {
				t.Errorf("first listing query %q", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"messages":[{"id":"m1","threadId":"t1"},{"id":"m2","threadId":"t2"}]}`)
		case strings.HasPrefix(r.URL.Path, "/users/me/messages/"):
			id := strings.TrimPrefix(r.URL.Path, "/users/me/messages/")
			m, ok := messages[id]
			if !ok {
				http.Error(w, `{"error":{"code":404}}`, http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(m)
		case r.URL.Path == "/users/me/history":
			q := r.URL.Query()
			if q.Get("startHistoryId") == "1" {
				http.Error(w, `{"error":{"code":404,"message":"Requested entity was not found."}}`, http.StatusNotFound)
				return
			}
			if q.Get("labelId") != "INBOX" {
				t.Errorf("history not limited to the inbox: %q", r.URL.RawQuery)
			}
			if q.Get("startHistoryId") != "500" {
				t.Errorf("history from %q", q.Get("startHistoryId"))
			}
			if q.Get("pageToken") == "" {
				// m2 was already seen at its version; mgone was deleted before we read it.
				fmt.Fprint(w, `{"history":[{"id":"510","messagesAdded":[{"message":{"id":"m3"}},{"message":{"id":"m2"}}]},{"id":"520","messagesAdded":[{"message":{"id":"mgone"}}]}],"nextPageToken":"p2","historyId":"600"}`)
				return
			}
			fmt.Fprint(w, `{"history":[{"id":"530","messagesAdded":[{"message":{"id":"m3"}}]}],"historyId":"610"}`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestGmailFirstPollTakesTheProfileCursorAndRecentInbox(t *testing.T) {
	f := &fakeGmail{}
	srv := f.server(t)
	defer srv.Close()
	g := &GmailSource{Client: srv.Client(), BaseURL: srv.URL}
	if g.Name() != ab.SourceGmail {
		t.Fatalf("name %q", g.Name())
	}
	sigs, next, err := g.Poll(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if next != "500" || len(sigs) != 2 {
		t.Fatalf("first poll: next=%q %d signals", next, len(sigs))
	}
	m1 := sigs[0]
	if m1.Source != ab.SourceGmail || m1.ExternalID != "m1" || m1.Version != "480" || m1.ThreadKey != "t1" ||
		m1.Subject != "Your flight AC342 is cancelled" || m1.Body != "Rebooked on UA902." || m1.Scope != "" ||
		m1.OccurredAt.UnixMilli() != 1764579600000 {
		t.Fatalf("m1 = %+v", m1)
	}
	if len(m1.Actors) < 2 || m1.Actors[0] != "desk@air.example" || m1.Actors[1] != "me@example.test" {
		t.Fatalf("actors %v", m1.Actors)
	}
	m2 := sigs[1]
	if m2.Headers["List-Unsubscribe"] == "" || m2.Headers["Precedence"] != "bulk" ||
		!strings.Contains(m2.Headers["X-Gmail-Labels"], "CATEGORY_PROMOTIONS") || m2.Headers["X-Secret-Header"] != "" {
		t.Fatalf("headers %v", m2.Headers)
	}
	if len(m1.Links) != 1 || m1.Links[0].Label == "" || !strings.Contains(m1.Links[0].Target, "m1") {
		t.Fatalf("links %v", m1.Links)
	}
}

func TestGmailHistoryPagesAndReplaysAreNotDuplicated(t *testing.T) {
	f := &fakeGmail{}
	srv := f.server(t)
	defer srv.Close()
	g := &GmailSource{Client: srv.Client(), BaseURL: srv.URL}
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()

	sigs, next, err := g.Poll(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if fresh, err := s.IngestBatch(ctx, ab.ScopePersonal, g.Name(), sigs, next); err != nil || len(fresh) != 2 {
		t.Fatalf("first batch %d %v", len(fresh), err)
	}
	cursor, _ := s.Cursor(ctx, g.Name(), ab.ScopePersonal)
	sigs, next, err = g.Poll(ctx, cursor)
	if err != nil {
		t.Fatal(err)
	}
	if next != "610" {
		t.Fatalf("next cursor %q, want the last page's 610", next)
	}
	ids := []string{}
	for _, sig := range sigs {
		ids = append(ids, sig.ExternalID)
	}
	if strings.Join(ids, ",") != "m3,m2" {
		t.Fatalf("history poll returned %v, want m3 once and m2", ids)
	}
	fresh, err := s.IngestBatch(ctx, ab.ScopePersonal, g.Name(), sigs, next)
	if err != nil || len(fresh) != 1 || fresh[0].ExternalID != "m3" {
		t.Fatalf("second batch: %+v %v", fresh, err)
	}
	if thread, _ := s.SignalsByThread(ctx, ab.ScopePersonal, "t1"); len(thread) != 2 {
		t.Fatalf("thread t1 has %d signals", len(thread))
	}
}

func TestGmailPageCapNeverSkipsUnreadHistory(t *testing.T) {
	f := &fakeGmail{}
	srv := f.server(t)
	defer srv.Close()
	g := &GmailSource{Client: srv.Client(), BaseURL: srv.URL, MaxHistoryPages: 1}
	_, next, err := g.Poll(context.Background(), "500")
	if err != nil {
		t.Fatal(err)
	}
	if next != "520" {
		t.Fatalf("cursor after a capped poll = %q, want the last record read (520), not the mailbox head", next)
	}
}

func TestGmailExpiredHistoryResyncs(t *testing.T) {
	f := &fakeGmail{}
	srv := f.server(t)
	defer srv.Close()
	g := &GmailSource{Client: srv.Client(), BaseURL: srv.URL}
	sigs, next, err := g.Poll(context.Background(), "1")
	if err != nil || next != "500" || len(sigs) != 2 {
		t.Fatalf("resync: next=%q %d signals err=%v", next, len(sigs), err)
	}
}
