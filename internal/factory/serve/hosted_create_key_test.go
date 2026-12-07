package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// createKeyed sends one keyed create as who and answers its status and body.
func createKeyed(rg *hostedRig, ctx context.Context, who string, query url.Values) (int, struct {
	ID         string
	Workstream string
	Repeated   bool
}) {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, hostedSessionsPath+"?"+query.Encode(), nil)
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+rg.tokens[who])
	w := httptest.NewRecorder()
	rg.h.ServeHTTP(w, r)
	var out struct {
		ID         string
		Workstream string
		Repeated   bool
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// hostCreates is how many chats the chats' host was asked to make.
func hostCreates(rg *hostedRig) int {
	made := 0
	for _, seen := range rg.host.requests() {
		if seen.method == http.MethodPost && seen.path == "/v1/sessions" {
			made++
		}
	}
	return made
}

// A HOSTED CHAT CREATE CAN BE SENT AGAIN. A create made under a key whose
// caller hung up before the answer still makes its chat, and the same key
// answers that chat again, marked as a repeat, however many times it is sent,
// at the same moment or later, and after a restart. The key is the caller's
// own and bound to what it asked for: the same key on another create is
// refused, another person's key makes their own chat, and a new key makes a
// new chat.
func TestHostedCreateUnderOneKeyMakesOneChat(t *testing.T) {
	rg := newHostedRig(t)
	checkout := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	ask := url.Values{"operation": {"op-1"}, "client_id": {"first-1"}, "workstream": {checkout.ID}}

	// The caller hangs up before any answer: the chat is made all the same.
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	createKeyed(rg, gone, "abir", ask)
	if hostCreates(rg) != 1 {
		t.Fatalf("a create whose caller hung up asked the host %d times", hostCreates(rg))
	}
	status, again := createKeyed(rg, context.Background(), "abir", ask)
	if status != http.StatusOK || !again.Repeated || !hostedIDForm.MatchString(again.ID) || again.Workstream != checkout.ID {
		t.Fatalf("the retry = %d %+v, want the made chat as a repeat", status, again)
	}
	if hostCreates(rg) != 1 {
		t.Fatalf("the retry made another chat: %d creates", hostCreates(rg))
	}
	chat := again.ID

	t.Run("repeats at the same moment answer the same chat", func(t *testing.T) {
		var wg sync.WaitGroup
		ids := make([]string, 8)
		for i := range ids {
			wg.Go(func() {
				_, got := createKeyed(rg, context.Background(), "abir", url.Values{"operation": {"op-2"}, "client_id": {"first-2"}})
				ids[i] = got.ID
			})
		}
		wg.Wait()
		for _, id := range ids {
			if id != ids[0] || !hostedIDForm.MatchString(id) {
				t.Fatalf("concurrent repeats answered %v", ids)
			}
		}
		if hostCreates(rg) != 2 {
			t.Fatalf("eight concurrent sends of one key made %d chats in all", hostCreates(rg)-1)
		}
	})

	t.Run("the same key on another create is refused", func(t *testing.T) {
		for _, changed := range []url.Values{
			{"operation": {"op-1"}, "client_id": {"first-other"}, "workstream": {checkout.ID}},
			{"operation": {"op-1"}, "client_id": {"first-1"}},
			{"operation": {"op-1"}, "client_id": {"first-1"}, "workstream": {checkout.ID}, "model": {"model-b"}},
		} {
			r := httptest.NewRequest(http.MethodPost, hostedSessionsPath+"?"+changed.Encode(), nil)
			r.RemoteAddr = "192.0.2.1:1234"
			r.Header.Set("Authorization", "Bearer "+rg.tokens["abir"])
			w := httptest.NewRecorder()
			rg.h.ServeHTTP(w, r)
			if w.Code != http.StatusConflict || errorOf(t, w.Body.Bytes()) != api.HostedCreateKeyReused {
				t.Fatalf("%v = %d %s", changed, w.Code, w.Body)
			}
		}
		if hostCreates(rg) != 2 {
			t.Fatalf("a refused key made a chat")
		}
	})

	t.Run("a key is its caller's own, and a new key is a new chat", func(t *testing.T) {
		_, theirs := createKeyed(rg, context.Background(), "mia", url.Values{"operation": {"op-1"}, "client_id": {"first-1"}})
		_, fresh := createKeyed(rg, context.Background(), "abir", url.Values{"operation": {"op-3"}, "client_id": {"first-3"}, "workstream": {checkout.ID}})
		if theirs.ID == chat || fresh.ID == chat || theirs.ID == fresh.ID || theirs.Repeated || fresh.Repeated {
			t.Fatalf("another person's key = %+v, a new key = %+v, the first chat %s", theirs, fresh, chat)
		}
		if rg.host.ownerOf(theirs.ID) != "mia" {
			t.Fatalf("mia's key made a chat for %q", rg.host.ownerOf(theirs.ID))
		}
	})

	t.Run("keys outlast a restart", func(t *testing.T) {
		before := hostCreates(rg)
		rg.configure(t, func(*HostedConfig) {})
		_, got := createKeyed(rg, context.Background(), "abir", ask)
		if got.ID != chat || !got.Repeated || hostCreates(rg) != before {
			t.Fatalf("after a restart the key answered %+v with %d creates, want %s", got, hostCreates(rg)-before, chat)
		}
	})

	t.Run("a key whose chat was deleted makes a new one", func(t *testing.T) {
		rg.do(t, "abir", http.MethodDelete, hostedSessionsPath+"/"+chat, -1, nil, http.StatusNoContent, nil)
		status, got := createKeyed(rg, context.Background(), "abir", ask)
		if status != http.StatusCreated || got.ID == chat || got.Repeated {
			t.Fatalf("the key of a deleted chat = %d %+v", status, got)
		}
	})

	t.Run("a key that cannot be one is refused", func(t *testing.T) {
		status, _ := createKeyed(rg, context.Background(), "abir", url.Values{"operation": {strings.Repeat("k", 201)}})
		if status != http.StatusUnprocessableEntity {
			t.Fatalf("a 201-character key = %d", status)
		}
	})
}
