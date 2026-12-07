package connect

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// THE ASK IS WHAT THE CALLS NEED, NO MORE. Every Gmail request this plug makes
// is run against a stand-in that answers as Gmail does for a token granted
// exactly what the sign-in asks for: a call that permission does not authorize
// is refused with the 403 Google sends, and the call is recorded.
//
// Two things are held. Every operation the person has (search, read, send, the
// Inbox counts, the account lookup) works under reading and sending alone. And
// the set of calls made is exactly the set below, so a change that starts to
// write a draft, move a label or trash a message shows up here as a call this
// list does not know, which is the moment to ask for a wider permission on
// purpose rather than to find out from Google's review.
func TestEveryGmailCallIsAuthorizedByWhatTheSignInAsksFor(t *testing.T) {
	const (
		mailAll  = "https://mail.google.com/"
		modify   = "https://www.googleapis.com/auth/gmail.modify"
		compose  = "https://www.googleapis.com/auth/gmail.compose"
		readonly = "https://www.googleapis.com/auth/gmail.readonly"
		send     = "https://www.googleapis.com/auth/gmail.send"
		events   = "https://www.googleapis.com/auth/calendar.events"
	)
	// What the token holds: the three the sign-in asks for, written out here
	// and not read from the plug.
	held := map[string]bool{readonly: true, send: true, events: true}

	// The permissions Gmail's reference documents for each call this plug
	// makes. A call is authorized when the token holds any one of them.
	accepts := map[string][]string{
		"GET profile":        {readonly, modify, compose, mailAll},
		"GET messages":       {readonly, modify, mailAll},
		"GET messages/{id}":  {readonly, modify, mailAll},
		"GET labels/{id}":    {readonly, modify, mailAll},
		"POST messages/send": {send, compose, modify, mailAll},
	}

	var mu sync.Mutex
	seen := map[string]bool{}
	mux := http.NewServeMux()
	mux.HandleFunc("/gmail/v1/users/me/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/gmail/v1/users/me/")
		switch {
		case rest == "messages/send":
		case strings.HasPrefix(rest, "messages/"):
			rest = "messages/{id}"
		case strings.HasPrefix(rest, "labels/"):
			rest = "labels/{id}"
		}
		call := r.Method + " " + rest
		mu.Lock()
		seen[call] = true
		mu.Unlock()

		authorized := false
		for _, scope := range accepts[call] {
			authorized = authorized || held[scope]
		}
		if !authorized {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":403,"message":"Request had insufficient authentication scopes."}}`))
			return
		}
		switch call {
		case "GET profile":
			writeJSON(t, w, map[string]any{"emailAddress": "me@example.com"})
		case "GET messages":
			writeJSON(t, w, map[string]any{"messages": []map[string]string{{"id": "m1"}}})
		case "GET messages/{id}":
			writeJSON(t, w, map[string]any{
				"id": "m1", "snippet": "Are you free at noon?", "internalDate": "1786785120000",
				"payload": map[string]any{
					"mimeType": "text/plain",
					"headers":  []map[string]string{{"name": "Subject", "value": "Lunch"}},
					"body":     map[string]string{"data": encode("Are you free at noon?")},
				},
			})
		case "GET labels/{id}":
			writeJSON(t, w, map[string]any{"messagesTotal": 12, "messagesUnread": 3})
		case "POST messages/send":
			writeJSON(t, w, map[string]any{"id": "sent-1"})
		}
	})
	fakeService(t, mux)

	ctx := context.Background()
	client := &http.Client{}
	if _, err := GmailSearch(ctx, client, "from:alice", 5); err != nil {
		t.Errorf("searching mail with reading alone: %v", err)
	}
	if _, err := GmailRead(ctx, client, "m1"); err != nil {
		t.Errorf("reading a message with reading alone: %v", err)
	}
	if _, err := GmailSend(ctx, client, "alice@example.com", "", "Lunch", "Noon works."); err != nil {
		t.Errorf("sending mail with sending alone: %v", err)
	}
	if address, err := (google{}).Account(ctx, client); err != nil || address != "me@example.com" {
		t.Errorf("the account lookup: %q, %v", address, err)
	}
	day, err := GoogleDay(ctx, client, "UTC", time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC), GoogleDayReads{Mail: true})
	if err != nil || day.Mail == nil || day.Mail.Total != 12 || day.Mail.Unread != 3 {
		t.Errorf("the Inbox counts: %+v, %v", day.Mail, err)
	}

	var calls []string
	for call := range seen {
		calls = append(calls, call)
	}
	sort.Strings(calls)
	var known []string
	for call := range accepts {
		known = append(known, call)
	}
	sort.Strings(known)
	if strings.Join(calls, ", ") != strings.Join(known, ", ") {
		t.Errorf("Gmail calls made = [%s], want exactly [%s]: a call outside this list needs a permission the sign-in does not ask for",
			strings.Join(calls, ", "), strings.Join(known, ", "))
	}
}
