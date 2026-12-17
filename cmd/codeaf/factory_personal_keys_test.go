package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestFactoryPersonalKeysWithoutHostedChats(t *testing.T) {
	const testServerKey = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	t.Setenv("CODEAF_HOME", t.TempDir())
	t.Setenv("CODEAF_HOSTED_URL", "")
	t.Setenv("CODEAF_SERVER_KEY", testServerKey)

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	tokensPath := filepath.Join(st.Root(), "tokens.json")
	svc, err := startFactoryService(context.Background(), st, factory.LocalSeam(st, time.Now()), l, "floor-secret", tokensPath, factoryHostConfig{Mode: api.FactoryTeam})
	if err != nil {
		t.Fatalf("startFactoryService: %v", err)
	}
	defer svc.close()

	opLink, err := svc.handler.MintOperatorLink(false)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	signUp := func(linkToken, handle, password string) string {
		t.Helper()
		query := url.Values{"url": {svc.url}, "operator": {"true"}}
		link := "codeaf://factory/join?" + query.Encode() + "#token=" + url.QueryEscape(linkToken)
		body, _ := json.Marshal(api.FactoryAccessRequest{Link: link, Verb: "sign_up", Username: handle, Password: password})
		resp, err := client.Post(svc.url+"/v1/factory-access", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out api.FactoryAccess
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || out.State != "joined" || out.AccessToken == "" {
			t.Fatalf("signup %s = %d %+v", handle, resp.StatusCode, out)
		}
		return out.AccessToken
	}
	opToken := signUp(opLink.Token, "santosh", "operator-pass-123456")

	req, _ := http.NewRequest(http.MethodGet, svc.url+"/v1/org/scope", nil)
	req.Header.Set("Authorization", "Bearer "+opToken)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var scope api.OrgScope
	if err := json.NewDecoder(resp.Body).Decode(&scope); err != nil {
		t.Fatal(err)
	}
	if !scope.PersonalKeys.Served {
		t.Fatalf("GET /v1/org/scope personal_keys.served = false, want true when CODEAF_SERVER_KEY is set without CODEAF_HOSTED_URL")
	}

	const ghSecret = "ghp_test_santosh_0001"
	req, _ = http.NewRequest(http.MethodPut, svc.url+"/v1/hosted/keys/github", strings.NewReader(`{"key":"`+ghSecret+`"}`))
	req.Header.Set("Authorization", "Bearer "+opToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("PUT /v1/hosted/keys/github = %d, want 204", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, svc.url+"/v1/hosted/keys", nil)
	req.Header.Set("Authorization", "Bearer "+opToken)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"provider":"github"`) || strings.Contains(string(raw), ghSecret) {
		t.Fatalf("GET /v1/hosted/keys = %d %s", resp.StatusCode, raw)
	}

	req, _ = http.NewRequest(http.MethodDelete, svc.url+"/v1/hosted/keys/github", nil)
	req.Header.Set("Authorization", "Bearer "+opToken)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /v1/hosted/keys/github = %d, want 204", resp.StatusCode)
	}
}

func TestFactoryPersonalKeysStartupChecksAndExclusions(t *testing.T) {
	t.Run("bad server key stops team server start without hosted chats", func(t *testing.T) {
		t.Setenv("CODEAF_HOME", t.TempDir())
		t.Setenv("CODEAF_HOSTED_URL", "")
		t.Setenv("CODEAF_SERVER_KEY", "not-a-valid-key-value")

		st, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()

		_, err = startFactoryService(context.Background(), st, factory.LocalSeam(st, time.Now()), l, "floor-secret", filepath.Join(st.Root(), "tokens.json"), factoryHostConfig{Mode: api.FactoryTeam})
		if err == nil || !strings.Contains(err.Error(), "CODEAF_SERVER_KEY") || strings.Contains(err.Error(), "not-a-valid-key-value") {
			t.Fatalf("startFactoryService with bad CODEAF_SERVER_KEY = %v", err)
		}
	})

	t.Run("in-app org server ignores CODEAF_SERVER_KEY and leaves key routes off", func(t *testing.T) {
		t.Setenv("CODEAF_HOME", t.TempDir())
		t.Setenv("CODEAF_HOSTED_URL", "")
		t.Setenv("CODEAF_SERVER_KEY", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")

		st, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()

		svc, err := startFactoryService(context.Background(), st, factory.LocalSeam(st, time.Now()), l, "floor-secret", filepath.Join(st.Root(), "tokens.json"), factoryHostConfig{Mode: api.FactoryTeam, appHosted: true})
		if err != nil {
			t.Fatalf("appHosted startFactoryService: %v", err)
		}
		defer svc.close()

		req, _ := http.NewRequest(http.MethodGet, svc.url+"/v1/hosted/keys", nil)
		req.Header.Set("Authorization", "Bearer floor-secret")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("appHosted GET /v1/hosted/keys = %d, want 404", resp.StatusCode)
		}
	})

	t.Run("solo server ignores CODEAF_SERVER_KEY and leaves key routes off", func(t *testing.T) {
		t.Setenv("CODEAF_HOME", t.TempDir())
		t.Setenv("CODEAF_HOSTED_URL", "")
		t.Setenv("CODEAF_SERVER_KEY", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")

		st, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()

		svc, err := startFactoryService(context.Background(), st, factory.LocalSeam(st, time.Now()), l, "", "")
		if err != nil {
			t.Fatalf("solo startFactoryService: %v", err)
		}
		defer svc.close()

		resp, err := http.Get(svc.url + "/v1/hosted/keys")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("solo GET /v1/hosted/keys = %d, want 404", resp.StatusCode)
		}
	})
}
