package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestAppInboxMarksForSignedInMemberAndSoloOwner(t *testing.T) {
	for _, mode := range []string{api.FactoryTeam, api.FactorySolo} {
		t.Run(mode, func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			clock := &factoryClock{at: time.Now().UTC()}
			github := newFakeGitHub()
			h := serve.New(factory.Seam{
				Load: func() (factory.Snapshot, error) { return factory.Snapshot{}, nil },
				GitHub: func(context.Context) (factory.GitHubLink, error) {
					return factory.GitHubLink{Login: "owner", Via: factory.ViaToken}, nil
				},
			}, serve.Config{Mode: mode, AccessToken: testHostToken, Store: st, Now: clock.now,
				GitHubClientID: "client", GitHubHTTPClient: github.client()})
			t.Cleanup(h.Close)
			hub := testFactoryHub(t)
			hub.now = clock.now
			hub.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				r = r.Clone(r.Context())
				r.RemoteAddr = "192.0.2.1:1234"
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w.Result(), nil
			})
			desk := newFactoryWire(t, hub)
			var conn appwire.FactoryConnection
			desk.must("factory.attach", map[string]any{"url": "https://factory.test", "token": testHostToken}, &conn)
			person := "owner"
			if mode == api.FactoryTeam {
				var flow appwire.FactorySignIn
				desk.must("factory.sign_in_start", map[string]any{"factory": conn.ID, "caller": "window"}, &flow)
				github.grant("github-device-secret-1")
				clock.advance(6 * time.Second)
				var signed appwire.FactorySignInState
				desk.must("factory.sign_in_poll", map[string]any{"flow": flow.Flow, "caller": "window"}, &signed)
				if signed.State != appwire.SignInSignedIn || signed.Me == nil || signed.Me.Handle != "alice" {
					t.Fatalf("the member's sign-in: %+v", signed)
				}
				person = "alice"
			}
			var wrote, read factory.InboxMarks
			until := clock.now().Add(time.Hour).UnixMilli()
			desk.must("factory.org_inbox_marks_set", map[string]any{"connection": conn.ID, "marks": []map[string]any{
				{"key": "task/mine", "read": "3", "done": "3", "snooze_until": until},
			}}, &wrote)
			desk.must("factory.org_inbox_marks", map[string]any{"connection": conn.ID}, &read)
			want := []factory.InboxMark{{Key: "task/mine", Read: "3", Done: "3", SnoozeUntil: until, At: clock.now().UnixMilli()}}
			if !reflect.DeepEqual(wrote.Marks, want) || !reflect.DeepEqual(read.Marks, want) {
				t.Fatalf("the desktop's write and read: %+v, %+v; want %+v", wrote, read, want)
			}
			kept, err := st.InboxMarks(person, 0)
			if err != nil || !reflect.DeepEqual(kept.Marks, want) {
				t.Fatalf("%s's marks: %+v, %v", person, kept, err)
			}
			if mode == api.FactoryTeam {
				owner, err := st.InboxMarks("owner", 0)
				if err != nil || len(owner.Marks) != 0 {
					t.Fatalf("the member's write changed the host's marks: %+v, %v", owner, err)
				}
			}
		})
	}
}

// PERSONAL'S MARKS ARE THIS ENGINE'S, KEPT ACROSS A RESTART: a read of a fresh
// home makes no file and starts the next read where it did, a write is stamped
// with the engine's clock and told to every window as inbox_marks.changed
// {at}, and a backend made again over the same file reads what the last one
// wrote, answering at just past the newest mark.
func TestAppPersonalInboxMarksAreKeptAndToldToEveryWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3", "inbox_marks.db")
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	backend := func() (*appBackend, *appRecorder) {
		rec := newAppRecorder()
		return &appBackend{emit: rec, now: func() time.Time { return now }, inboxMarksPath: path}, rec
	}
	b, rec := backend()
	out, err := appwire.Call(b, "factory.inbox_marks", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := *out.(*factory.InboxMarks); got.Marks == nil || len(got.Marks) != 0 || got.At != 0 {
		t.Fatalf("a fresh read: %+v", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a read made the file: %v", err)
	}
	out, err = appwire.Call(b, "factory.inbox_marks_set", json.RawMessage(`{"marks":[{"key":"task/t1","read":"3","done":"3"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []factory.InboxMark{{Key: "task/t1", Read: "3", Done: "3", At: now.UnixMilli()}}
	if got := *out.(*factory.InboxMarks); !reflect.DeepEqual(got.Marks, want) || got.At != now.UnixMilli() {
		t.Fatalf("the write answered %+v", got)
	}
	rec.mu.Lock()
	events, data := append([]string(nil), rec.events...), append([]any(nil), rec.data...)
	rec.mu.Unlock()
	if len(events) != 1 || events[0] != appwire.EventInboxMarksChanged || data[0] != (appwire.InboxMarksChanged{At: now.UnixMilli()}) {
		t.Fatalf("the windows heard %v %+v", events, data)
	}
	b.closeInboxMarks()
	if _, err := appwire.Call(b, "factory.inbox_marks", json.RawMessage(`{}`)); err == nil {
		t.Fatal("a closed backend answered")
	}

	now = now.Add(time.Minute)
	again, _ := backend()
	defer again.closeInboxMarks()
	if _, err := appwire.Call(again, "factory.inbox_marks_set", json.RawMessage(`{"marks":[{"key":"task/t1","done":""}]}`)); err != nil {
		t.Fatal(err)
	}
	out, err = appwire.Call(again, "factory.inbox_marks", json.RawMessage(`{}`))
	want = []factory.InboxMark{{Key: "task/t1", Read: "3", At: now.UnixMilli()}}
	if err != nil || !reflect.DeepEqual(out.(*factory.InboxMarks).Marks, want) || out.(*factory.InboxMarks).At != now.UnixMilli()+1 {
		t.Fatalf("after a restart: %+v %v", out, err)
	}
	if _, err := appwire.Call(again, "factory.inbox_marks_set", json.RawMessage(`{"marks":[{"key":""}]}`)); err == nil {
		t.Fatal("an empty key was kept")
	}
}
