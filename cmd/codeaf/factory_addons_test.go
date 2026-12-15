package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// Contract item 2: org_addons in config.yaml survives token rotation and
// CODEAF_ORG_ADDONS env wins over config.yaml.
func TestFactoryConfigOrgAddonsAndEnvPrecedence(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "config.yaml")
	yamlDoc := `mode: team
listen: 127.0.0.1:9876
org_addons:
  - id: from-file
    name: From File
    icon: shield
    url: https://file.example.com/app
`
	if err := writeFactoryPrivate(path, []byte(yamlDoc)); err != nil {
		t.Fatal(err)
	}
	for _, rotate := range []bool{false, true} {
		cfg, err := factoryHostConfigAt(path, rotate)
		if err != nil {
			t.Fatalf("rotate=%v: %v", rotate, err)
		}
		if len(cfg.OrgAddons) != 1 || cfg.OrgAddons[0].ID != "from-file" || cfg.OrgAddons[0].URL != "https://file.example.com/app" {
			t.Fatalf("rotate=%v: org_addons = %+v", rotate, cfg.OrgAddons)
		}
	}

	// Config file used when env is unset.
	fromFile := resolveOrgAddons([]api.OrgAddon{{ID: "from-file", Name: "From File", URL: "https://file.example.com"}},
		func(string) (string, bool) { return "", false }, func(string, ...any) {})
	if len(fromFile) != 1 || fromFile[0].ID != "from-file" {
		t.Fatalf("without env: got %+v", fromFile)
	}

	// Env wins over config file when set.
	fromEnv := resolveOrgAddons([]api.OrgAddon{{ID: "from-file", Name: "From File", URL: "https://file.example.com"}},
		func(k string) (string, bool) {
			if k == "CODEAF_ORG_ADDONS" {
				return `[{"id":"from-env","name":"From Env","url":"https://env.example.com"}]`, true
			}
			return "", false
		}, func(string, ...any) {})
	if len(fromEnv) != 1 || fromEnv[0].ID != "from-env" {
		t.Fatalf("with env: got %+v", fromEnv)
	}

	// Explicit empty JSON list in env overrides config file.
	emptyEnv := resolveOrgAddons([]api.OrgAddon{{ID: "from-file", Name: "From File", URL: "https://file.example.com"}},
		func(k string) (string, bool) {
			if k == "CODEAF_ORG_ADDONS" {
				return `[]`, true
			}
			return "", false
		}, func(string, ...any) {})
	if len(emptyEnv) != 0 {
		t.Fatalf("empty env list: got %+v, want empty", emptyEnv)
	}
}

// Contract items 1, 3, 5, 6: startFactoryService reads CODEAF_ORG_ADDONS and
// CODEAF_ORG_ADDON_TOKEN from the environment and wires them to the org server.
func TestStartFactoryServiceWiresOrgAddonsFromEnv(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("CODEAF_HOME", homeDir)
	t.Setenv("CODEAF_ORG_ADDONS", `[{"id":"example","name":"Example","icon":"shield","url":"https://addons.example.com/ui"}]`)
	const addonToken = "service-addon-redeem-secret-32chars"
	t.Setenv("CODEAF_ORG_ADDON_TOKEN", addonToken)

	st, err := store.Open(filepath.Join(homeDir, "factory"))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tokensPath := filepath.Join(homeDir, "factory", "tokens.json")
	svc, err := startFactoryService(ctx, st, factory.LocalSeam(st, time.Now()), ln, "host-floor-token", tokensPath, factoryHostConfig{Mode: api.FactoryTeam, Name: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.close()

	get := func(path, tok string) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, svc.url+path, nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	// /v1/about never lists add-ons.
	status, aboutBody := get("/v1/about", "")
	if status != http.StatusOK || strings.Contains(string(aboutBody), "addons.example.com") {
		t.Fatalf("GET /v1/about = %d %s", status, aboutBody)
	}
	// /v1/org lists configured add-ons.
	status, orgBody := get("/v1/org", "host-floor-token")
	if status != http.StatusOK {
		t.Fatalf("GET /v1/org = %d %s", status, orgBody)
	}
	var prof api.OrgProfile
	if err := json.Unmarshal(orgBody, &prof); err != nil || len(prof.Addons) != 1 || prof.Addons[0].ID != "example" {
		t.Fatalf("GET /v1/org profile = %+v (err=%v)", prof, err)
	}
	// /v1/features includes org_addons.
	status, featBody := get("/v1/features", "host-floor-token")
	if status != http.StatusOK {
		t.Fatalf("GET /v1/features = %d %s", status, featBody)
	}
	var feats api.Features
	if err := json.Unmarshal(featBody, &feats); err != nil || !slices.Contains(feats.Features, api.FeatureOrgAddons) {
		t.Fatalf("GET /v1/features = %+v (err=%v)", feats, err)
	}
	// /v1/addons/redeem authenticates against CODEAF_ORG_ADDON_TOKEN (401 on wrong bearer, 400 invalid_code on right bearer with unknown code).
	postRedeem := func(tok string) (int, string) {
		req, _ := http.NewRequest(http.MethodPost, svc.url+"/v1/addons/redeem", strings.NewReader(`{"addon_id":"example","code":"unknown"}`))
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := postRedeem("wrong"); code != http.StatusUnauthorized {
		t.Fatalf("wrong bearer redeem = %d %s, want 401", code, body)
	}
	if code, body := postRedeem(addonToken); code != http.StatusBadRequest || !strings.Contains(body, `"invalid_code"`) {
		t.Fatalf("right bearer unknown code redeem = %d %s, want 400 invalid_code", code, body)
	}
}

// Contract item 7: Engine RPCs factory.org_addons and factory.org_addon_code
// work end-to-end over the appwire server, handle older servers without the
// addons field, and never log the minted code.
func TestOrgAddonsAndCodeEndToEndOverWire(t *testing.T) {
	const handoffCode = "wire-addon-code-secret-9876543210"
	o, wire, id := attachOrg(t)

	// 1. Server without addons field -> factory.org_addons returns [].
	o.mu.Lock()
	o.answer = func(method, uri string) (int, any) {
		if method == http.MethodGet && uri == "/v1/org" {
			return http.StatusOK, map[string]any{"name": "Acme", "set_up": true}
		}
		return 0, nil
	}
	o.mu.Unlock()
	var empty appwire.OrgAddons
	wire.must("factory.org_addons", map[string]any{"connection": id}, &empty)
	if empty.Addons == nil || len(empty.Addons) != 0 {
		t.Fatalf("older server factory.org_addons = %#v, want empty non-nil slice", empty.Addons)
	}

	// 2. Server with addons field -> factory.org_addons returns list; factory.org_addon_code returns code.
	o.mu.Lock()
	o.answer = func(method, uri string) (int, any) {
		switch method + " " + uri {
		case "GET /v1/org":
			return http.StatusOK, map[string]any{
				"name":   "Acme",
				"set_up": true,
				"addons": []map[string]any{
					{"id": "example", "name": "Example", "icon": "shield", "url": "https://addons.example.com/ui"},
				},
			}
		case "POST /v1/addons/example/code":
			return http.StatusOK, map[string]any{
				"code":       handoffCode,
				"expires_in": 60,
				"origin":     "https://addons.example.com",
			}
		default:
			return 0, nil
		}
	}
	o.mu.Unlock()

	var list appwire.OrgAddons
	wire.must("factory.org_addons", map[string]any{"connection": id}, &list)
	if len(list.Addons) != 1 || list.Addons[0].ID != "example" || list.Addons[0].Name != "Example" || list.Addons[0].Icon != "shield" {
		t.Fatalf("factory.org_addons = %+v", list)
	}

	var logBuf bytes.Buffer
	savedLog := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(savedLog) })

	var minted appwire.OrgAddonCode
	wire.must("factory.org_addon_code", map[string]any{"connection": id, "addon_id": "example"}, &minted)
	if minted.Code != handoffCode || minted.ExpiresIn != 60 || minted.Origin != "https://addons.example.com" {
		t.Fatalf("factory.org_addon_code = %+v", minted)
	}

	// Code must not appear in process logs or any wire log/event frame (only the direct RPC result).
	if strings.Contains(logBuf.String(), handoffCode) {
		t.Fatalf("log output contained add-on code: %s", logBuf.String())
	}
	wire.mu.Lock()
	lines := append([]string(nil), wire.lines...)
	wire.mu.Unlock()
	codeFrames := 0
	for _, line := range lines {
		if strings.Contains(line, handoffCode) {
			codeFrames++
			if !strings.Contains(line, `"result"`) {
				t.Fatalf("non-result wire frame leaked add-on code: %s", line)
			}
		}
	}
	if codeFrames != 1 {
		t.Fatalf("expected add-on code in exactly 1 RPC result frame, saw %d", codeFrames)
	}
	wire.neverSaid(testHostToken)
}
