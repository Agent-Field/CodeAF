package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestAppFactoryConnectionUnclaimed(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		unclaimed   bool
	}{
		{"unclaimed", `,"claimed":false`, true},
		{"claimed", `,"claimed":true`, false},
		{"older", "", false},
		{"unknown", `,"claimed":null`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			hub := testFactoryHub(t)
			hub.client.Transport = roundTripper(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				switch r.URL.Path {
				case "/v1/about":
					reads.Add(1)
					fmt.Fprintf(w, `{"factory":{"name":"Acme"},"contract":2,"sign_in":["passkey","password"]%s}`, tc.field)
				case "/v1/me":
					http.Error(w, `{"error":"sign in"}`, http.StatusUnauthorized)
				default:
					http.NotFound(w, r)
				}
				return w.Result(), nil
			})
			clock := &factoryClock{at: time.Now()}
			hub.now = clock.now
			wire := newFactoryWire(t, hub)
			check := func(raw json.RawMessage) {
				t.Helper()
				var conn struct {
					State     string   `json:"state"`
					SignIn    []string `json:"sign_in"`
					Unclaimed *bool    `json:"unclaimed"`
				}
				if err := json.Unmarshal(raw, &conn); err != nil {
					t.Fatal(err)
				}
				if conn.State != appwire.FactorySignedOut || strings.Join(conn.SignIn, ",") != "passkey,password" {
					t.Fatalf("connection = %s", raw)
				}
				if tc.unclaimed {
					if conn.Unclaimed == nil || !*conn.Unclaimed {
						t.Fatalf("unclaimed server connection = %s", raw)
					}
				} else if conn.Unclaimed != nil {
					t.Fatalf("connection must omit unclaimed: %s", raw)
				}
			}
			var raw json.RawMessage
			wire.must("factory.attach", map[string]any{"url": "https://org.test"}, &raw)
			check(raw)
			before := reads.Load()
			list := func() {
				t.Helper()
				var out struct {
					Factories []json.RawMessage `json:"factories"`
				}
				wire.must("factory.list", struct{}{}, &out)
				if len(out.Factories) != 1 {
					t.Fatalf("list = %+v", out)
				}
				check(out.Factories[0])
			}
			list()
			if reads.Load() != before {
				t.Fatal("listing did not reuse the about cache")
			}
			// An unclaimed answer is asked again soon: someone may claim it
			// elsewhere. Any other answer keeps the usual life.
			clock.advance(appSignInMiss + time.Second)
			list()
			want := before
			if tc.unclaimed {
				want++
			}
			if reads.Load() != want {
				t.Fatalf("about reads after %v = %d, want %d", appSignInMiss, reads.Load(), want)
			}
			before = reads.Load()
			clock.advance(appFactoryFlowLife + time.Second)
			list()
			if reads.Load() != before+1 {
				t.Fatal("expired about cache did not refresh in one request")
			}
		})
	}
}

func TestAppFactoryUnclaimedClearsAfterOperatorClaim(t *testing.T) {
	wire, o := unclaimedFactoryWire(t)
	var conn appwire.FactoryConnection
	wire.must("factory.attach", map[string]any{"url": o.url}, &conn)
	if !conn.Unclaimed || conn.State != appwire.FactorySignedOut {
		t.Fatalf("before claim = %+v", conn)
	}
	link := o.operatorLink(t)
	var access appwire.FactoryAccess
	wire.must("factory.access_check", map[string]any{"link": link, "caller": "w1"}, &access)
	if c := loopbackList(t, wire); !c.Unclaimed {
		t.Fatalf("checking the link lost claim status: %+v", c)
	}
	wire.must("factory.access_sign_up", map[string]any{"link": link, "caller": "w1", "username": "owner", "password": "violet otter campsite drizzle"}, &access)
	if access.State != "joined" {
		t.Fatalf("claim = %+v", access)
	}
	if c := loopbackList(t, wire); c.Unclaimed || c.State != appwire.FactoryOK || !c.Operator {
		t.Fatalf("after claim = %+v", c)
	}
}

func TestAppFactoryAccessCheckBeforeAttachKeepsUnclaimed(t *testing.T) {
	wire, o := unclaimedFactoryWire(t)
	var access appwire.FactoryAccess
	wire.must("factory.access_check", map[string]any{"link": o.operatorLink(t), "caller": "w1"}, &access)
	var conn appwire.FactoryConnection
	wire.must("factory.attach", map[string]any{"url": o.url}, &conn)
	if !conn.Unclaimed || conn.State != appwire.FactorySignedOut {
		t.Fatalf("attach after checking the link = %+v", conn)
	}
}

func unclaimedFactoryWire(t *testing.T) (*factoryWire, *passwordOrg) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	o := &passwordOrg{url: "http://127.0.0.1:7400", tokensPath: filepath.Join(st.Root(), "tokens.json"), clock: &factoryClock{at: time.Now().UTC()}}
	h := serve.New(factory.Seam{Load: func() (factory.Snapshot, error) { return factory.Snapshot{}, nil }}, serve.Config{
		Name: "Acme", Address: o.url, Mode: api.FactoryTeam, AccessToken: testHostToken,
		Store: st, TokensPath: o.tokensPath, Now: o.clock.now,
	})
	t.Cleanup(h.Close)
	hub := testFactoryHub(t)
	hub.client.Transport = roundTripper(func(r *http.Request) (*http.Response, error) {
		r.RemoteAddr = "127.0.0.1:4000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result(), nil
	})
	return newFactoryWire(t, hub), o
}
