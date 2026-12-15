package serve

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const testAddonSharedToken = "org-addon-shared-bearer-secret-32chars"

type addonOrgFixture struct {
	*inviteOrg
	ownerToken  string
	adminToken  string
	memberToken string
	guestToken  string
	botToken    string
}

func newAddonOrgFixture(t *testing.T, addons []api.OrgAddon, addonToken string) *addonOrgFixture {
	t.Helper()
	o := newInviteOrg(t)
	// Configure add-ons directly on the handler by re-initializing its add-on config,
	// matching startup configuration in New.
	o.f.h.config.OrgAddons = addons
	o.f.h.config.OrgAddonToken = addonToken
	o.f.h.addons = nil
	o.f.h.addonsByID = nil
	o.f.h.initOrgAddons()

	// Invite a regular member ("sam") and a named admin ("alex") in Engineering team.
	_, samGate := o.invite(t, o.priya, api.InviteNew{Name: "Sam", Team: o.team.ID}, 201)
	samToken := signInHandle(t, o.f.h, o.g, &o.f.now, "sam", samGate)

	_, alexGate := o.invite(t, o.priya, api.InviteNew{Name: "Alex", Team: o.team.ID}, 201)
	alexToken := signInHandle(t, o.f.h, o.g, &o.f.now, "alex", alexGate)
	o.f.request(t, http.MethodPut, "/v1/people/alex/role", o.priya, map[string]string{"role": "admin"}, http.StatusOK, nil)

	// Invite a project-only guest ("vera").
	_, veraGate := o.invite(t, o.priya, api.InviteNew{Name: "Vera", Guest: true, Workstreams: []string{o.summit.ID}}, 201)
	veraToken := signInHandle(t, o.f.h, o.g, &o.f.now, "vera", veraGate)

	// Create a bot owned by sam.
	var createdBot api.BotCreated
	o.f.request(t, http.MethodPost, "/v1/bots", samToken, api.BotNew{Name: "CI Helper"}, http.StatusCreated, &createdBot)

	return &addonOrgFixture{
		inviteOrg:   o,
		ownerToken:  o.priya,
		adminToken:  alexToken,
		memberToken: samToken,
		guestToken:  veraToken,
		botToken:    createdBot.Token,
	}
}

func sendAddonRaw(h *Handler, method, path, bearerToken string, body any) *httptest.ResponseRecorder {
	return sendAddonFrom(h, "192.0.2.1:1234", method, path, bearerToken, "", body)
}

func sendAddonFrom(h *Handler, remoteAddr, method, path, bearerToken, idempotencyKey string, body any) *httptest.ResponseRecorder {
	var payload string
	if body != nil {
		b, _ := json.Marshal(body)
		payload = string(b)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(payload))
	req.RemoteAddr = remoteAddr
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Contract item 1: With CODEAF_ORG_ADDONS set, a member's GET /v1/org lists the
// add-ons; a guest's and a bot's do not; /v1/about never.
func TestOrgAddonsVisibilityOnOrgAndAbout(t *testing.T) {
	raw := `[{"id":"example","name":"Example","icon":"shield","url":"https://addons.example.com/app"}]`
	addons := ParseOrgAddons(raw, func(string, ...any) {})
	fx := newAddonOrgFixture(t, addons, testAddonSharedToken)

	// Owner, named admin, and regular member all see the add-ons on GET /v1/org.
	for name, tok := range map[string]string{
		"owner":  fx.ownerToken,
		"admin":  fx.adminToken,
		"member": fx.memberToken,
	} {
		var profile api.OrgProfile
		fx.f.request(t, http.MethodGet, "/v1/org", tok, nil, http.StatusOK, &profile)
		if len(profile.Addons) != 1 || profile.Addons[0].ID != "example" || profile.Addons[0].Name != "Example" || profile.Addons[0].Icon != "shield" || profile.Addons[0].URL != "https://addons.example.com/app" {
			t.Fatalf("%s GET /v1/org addons = %+v", name, profile.Addons)
		}
	}

	// Guest calling GET /v1/org is refused and receives no addons field.
	guestRec := sendAddonRaw(fx.f.h, http.MethodGet, "/v1/org", fx.guestToken, nil)
	if guestRec.Code == http.StatusOK || strings.Contains(guestRec.Body.String(), `"addons"`) || strings.Contains(guestRec.Body.String(), "addons.example.com") {
		t.Fatalf("guest GET /v1/org = %d %s", guestRec.Code, guestRec.Body)
	}
	// Defense in depth: even calling getOrgProfile directly for a guest omits addons.
	guestDirectReq := httptest.NewRequest(http.MethodGet, "/v1/org", nil)
	guestDirectReq.RemoteAddr = "192.0.2.1:1234"
	guestDirectReq.Header.Set("Authorization", "Bearer "+fx.guestToken)
	guestDirectRec := httptest.NewRecorder()
	fx.f.h.getOrgProfile(guestDirectRec, guestDirectReq)
	if strings.Contains(guestDirectRec.Body.String(), `"addons"`) {
		t.Fatalf("direct getOrgProfile for guest leaked addons: %s", guestDirectRec.Body)
	}

	// Bot calling GET /v1/org is refused and receives no addons field.
	botRec := sendAddonRaw(fx.f.h, http.MethodGet, "/v1/org", fx.botToken, nil)
	if botRec.Code == http.StatusOK || strings.Contains(botRec.Body.String(), `"addons"`) || strings.Contains(botRec.Body.String(), "addons.example.com") {
		t.Fatalf("bot GET /v1/org = %d %s", botRec.Code, botRec.Body)
	}

	// Unauthenticated GET /v1/about never lists add-ons.
	aboutRec := sendAddonRaw(fx.f.h, http.MethodGet, "/v1/about", "", nil)
	if aboutRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/about = %d %s", aboutRec.Code, aboutRec.Body)
	}
	if strings.Contains(aboutRec.Body.String(), `"addons"`) || strings.Contains(aboutRec.Body.String(), "addons.example.com") {
		t.Fatalf("GET /v1/about leaked add-ons: %s", aboutRec.Body)
	}
}

// Contract item 2: Invalid entries (bad id, duplicate id, non-https remote url)
// are skipped with one log line each; valid ones remain.
func TestOrgAddonsValidationSkipsInvalidEntries(t *testing.T) {
	raw := `[
		{"id":"example","name":"Example","icon":"shield","url":"https://example.com/ui"},
		{"id":"Bad_ID","name":"Bad ID","url":"https://bad-id.example.com"},
		{"id":"example","name":"Duplicate","url":"https://dup.example.com"},
		{"id":"remote-http","name":"Plain HTTP","url":"http://remote.example.com"},
		{"id":"empty-name","name":"   ","url":"https://empty-name.example.com"},
		{"id":"long-name","name":"12345678901234567890123456789012345678901","url":"https://long.example.com"},
		{"id":"local-dev","name":"Local Dev","url":"http://localhost:8090/app"},
		{"id":"loopback-ip","name":"Loopback","url":"http://127.0.0.1:9000"},
		{"id":"loopback-v6","name":"Loopback v6","url":"http://[::1]:9001"},
		{"id":"bad-scheme","name":"JS","url":"javascript:alert(1)"},
		{"id":"with-creds","name":"Creds","url":"https://user:supersecret@creds.example.com"}
	]`
	var logs []string
	logf := func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf(format, args...))
	}
	valid := ParseOrgAddons(raw, logf)
	if len(valid) != 4 {
		t.Fatalf("valid addons = %+v, want 4", valid)
	}
	wantIDs := []string{"example", "local-dev", "loopback-ip", "loopback-v6"}
	gotIDs := []string{valid[0].ID, valid[1].ID, valid[2].ID, valid[3].ID}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("valid ids = %v, want %v", gotIDs, wantIDs)
	}
	if len(logs) != 7 {
		t.Fatalf("logged %d lines, want 7 (one per skipped entry):\n%s", len(logs), strings.Join(logs, "\n"))
	}
	for _, line := range logs {
		if strings.Contains(line, "supersecret") {
			t.Fatalf("log line leaked URL credentials: %s", line)
		}
	}
}

// Contract item 3: /v1/features has org_addons only when configured.
func TestOrgAddonsFeatureFlagPresentOnlyWhenConfigured(t *testing.T) {
	fxNone := newAddonOrgFixture(t, nil, "")
	var featsNone api.Features
	fxNone.f.request(t, http.MethodGet, "/v1/features", fxNone.memberToken, nil, http.StatusOK, &featsNone)
	if slices.Contains(featsNone.Features, api.FeatureOrgAddons) {
		t.Fatalf("features without add-ons listed %q: %v", api.FeatureOrgAddons, featsNone.Features)
	}

	fxSome := newAddonOrgFixture(t, []api.OrgAddon{{ID: "example", Name: "Example", URL: "https://example.com"}}, "")
	var featsSome api.Features
	fxSome.f.request(t, http.MethodGet, "/v1/features", fxSome.memberToken, nil, http.StatusOK, &featsSome)
	if !slices.Contains(featsSome.Features, api.FeatureOrgAddons) {
		t.Fatalf("features with add-ons omitted %q: %v", api.FeatureOrgAddons, featsSome.Features)
	}
}

// Contract item 4: /v1/me reports role correctly for owner, a named admin, a
// member and a guest, while keeping every existing field.
func TestMeReportsRoleForOwnerAdminMemberAndGuest(t *testing.T) {
	fx := newAddonOrgFixture(t, nil, "")

	cases := []struct {
		name     string
		token    string
		wantRole string
		wantOp   bool
		wantUser string
	}{
		{"owner", fx.ownerToken, "owner", true, "priya"},
		{"admin", fx.adminToken, "admin", false, "alex"},
		{"member", fx.memberToken, "member", false, "sam"},
		{"guest", fx.guestToken, "guest", false, "vera"},
	}
	for _, tc := range cases {
		var me api.Me
		fx.f.request(t, http.MethodGet, "/v1/me", tc.token, nil, http.StatusOK, &me)
		if me.Role != tc.wantRole {
			t.Errorf("%s: role = %q, want %q", tc.name, me.Role, tc.wantRole)
		}
		if me.Handle != tc.wantUser || me.Operator != tc.wantOp || me.SessionID == "" || me.Mode != api.FactoryTeam {
			t.Errorf("%s: existing /v1/me fields changed: %+v", tc.name, me)
		}
	}
}

// Contract item 5: Minting: member gets a code for a known id; 404 for unknown;
// guest/bot refused; codes stored only as hashes and capped at 20 per person.
func TestOrgAddonCodeMintingAndEviction(t *testing.T) {
	addons := []api.OrgAddon{
		{ID: "example", Name: "Example", Icon: "shield", URL: "https://addons.example.com:8443/app/home"},
	}
	fx := newAddonOrgFixture(t, addons, "") // unset token still allows minting

	// Member gets a code for a known id.
	var minted api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.memberToken, nil, http.StatusOK, &minted)
	if minted.Code == "" || minted.ExpiresIn != 60 || minted.Origin != "https://addons.example.com:8443" {
		t.Fatalf("minted = %+v", minted)
	}

	// Verify code is stored only as a SHA-256 hash.
	wantHash := sha256.Sum256([]byte(minted.Code))
	fx.f.h.addonCodes.mu.Lock()
	_, hashPresent := fx.f.h.addonCodes.byHash[wantHash]
	fx.f.h.addonCodes.mu.Unlock()
	if !hashPresent {
		t.Fatal("minted code hash was not stored")
	}

	// Unknown id -> 404.
	unknownRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/nonexistent/code", fx.memberToken, nil)
	if unknownRec.Code != http.StatusNotFound {
		t.Fatalf("unknown addon id = %d %s, want 404", unknownRec.Code, unknownRec.Body)
	}

	// Guest refused.
	guestRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/example/code", fx.guestToken, nil)
	if guestRec.Code != http.StatusForbidden {
		t.Fatalf("guest mint = %d %s, want 403", guestRec.Code, guestRec.Body)
	}

	// Bot refused.
	botRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/example/code", fx.botToken, nil)
	if botRec.Code != http.StatusForbidden {
		t.Fatalf("bot mint = %d %s, want 403", botRec.Code, botRec.Body)
	}

	// Per-person cap (20): minting 21 codes evicts the oldest.
	fx.f.h.addonToken = testAddonSharedToken
	var codes []string
	codes = append(codes, minted.Code)
	for i := 0; i < addonCodesPerPersonMax; i++ {
		var c api.OrgAddonCode
		fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.memberToken, nil, http.StatusOK, &c)
		codes = append(codes, c.Code)
	}
	// The first code (codes[0]) was evicted; the newest (codes[len-1]) is still valid.
	evictedRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
		api.OrgAddonRedeemRequest{AddonID: "example", Code: codes[0]})
	if evictedRec.Code != http.StatusBadRequest || !strings.Contains(evictedRec.Body.String(), `"invalid_code"`) {
		t.Fatalf("evicted code redeem = %d %s, want 400 invalid_code", evictedRec.Code, evictedRec.Body)
	}
	newestRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
		api.OrgAddonRedeemRequest{AddonID: "example", Code: codes[len(codes)-1]})
	if newestRec.Code != http.StatusOK {
		t.Fatalf("newest code redeem = %d %s, want 200", newestRec.Code, newestRec.Body)
	}
}

// Fix item 2: Idempotency-Key on /v1/addons/{id}/code never caches under
// <store>/idempotency/ and a second identical request mints a new code.
func TestOrgAddonMintSkipsIdempotencyCache(t *testing.T) {
	addons := []api.OrgAddon{{ID: "example", Name: "Example", URL: "https://addons.example.com"}}
	fx := newAddonOrgFixture(t, addons, testAddonSharedToken)

	rec1 := sendAddonFrom(fx.f.h, "192.0.2.1:1234", http.MethodPost, "/v1/addons/example/code", fx.memberToken, "idem-key-1", nil)
	rec2 := sendAddonFrom(fx.f.h, "192.0.2.1:1234", http.MethodPost, "/v1/addons/example/code", fx.memberToken, "idem-key-1", nil)
	if rec1.Code != http.StatusOK || rec2.Code != http.StatusOK {
		t.Fatalf("mint with idempotency key: %d, %d", rec1.Code, rec2.Code)
	}
	var c1, c2 api.OrgAddonCode
	if err := json.Unmarshal(rec1.Body.Bytes(), &c1); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &c2); err != nil {
		t.Fatal(err)
	}
	if c1.Code == "" || c2.Code == "" || c1.Code == c2.Code {
		t.Fatalf("expected two distinct codes, got %q and %q", c1.Code, c2.Code)
	}
	idemDir := filepath.Join(fx.f.st.Root(), "idempotency")
	if entries, err := os.ReadDir(idemDir); err == nil && len(entries) > 0 {
		t.Fatalf("idempotency dir must be empty for add-on mint, found %d files", len(entries))
	}
}

// Fix item 6: Minting prunes ALL expired codes across every person, not only
// the caller's own expired codes.
func TestOrgAddonMintPrunesAllExpiredCodes(t *testing.T) {
	addons := []api.OrgAddon{{ID: "example", Name: "Example", URL: "https://addons.example.com"}}
	fx := newAddonOrgFixture(t, addons, testAddonSharedToken)

	var samCode api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.memberToken, nil, http.StatusOK, &samCode)

	fx.f.now = fx.f.now.Add(61 * time.Second)

	var alexCode api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.adminToken, nil, http.StatusOK, &alexCode)

	fx.f.h.addonCodes.mu.Lock()
	hashCount := len(fx.f.h.addonCodes.byHash)
	_, samStillQueued := fx.f.h.addonCodes.byPerson["sam"]
	_, alexPresent := fx.f.h.addonCodes.byHash[sha256.Sum256([]byte(alexCode.Code))]
	fx.f.h.addonCodes.mu.Unlock()

	if hashCount != 1 || samStillQueued || !alexPresent {
		t.Fatalf("after cross-user expiry prune: hashCount=%d samStillQueued=%v alexPresent=%v", hashCount, samStillQueued, alexPresent)
	}
}

// Contract item 6: Redeem: correct bearer + fresh code -> identity with role;
// second redeem -> invalid_code; code older than 60s -> invalid_code; code for
// another add-on id -> invalid_code; wrong bearer -> 401; no token configured
// -> 503; revoked session -> invalid_code.
func TestOrgAddonCodeRedeemContract(t *testing.T) {
	addons := []api.OrgAddon{
		{ID: "example", Name: "Example", URL: "https://example.com"},
		{ID: "other", Name: "Other", URL: "https://other.example.com"},
	}

	// Unconfigured token -> mint succeeds, redeem returns 503 "add-on sign-in not configured".
	fxUnconf := newAddonOrgFixture(t, addons, "")
	var unconfCode api.OrgAddonCode
	fxUnconf.f.request(t, http.MethodPost, "/v1/addons/example/code", fxUnconf.memberToken, nil, http.StatusOK, &unconfCode)
	rec503 := sendAddonRaw(fxUnconf.f.h, http.MethodPost, "/v1/addons/redeem", "any-token",
		api.OrgAddonRedeemRequest{AddonID: "example", Code: unconfCode.Code})
	if rec503.Code != http.StatusServiceUnavailable || !strings.Contains(rec503.Body.String(), "add-on sign-in not configured") {
		t.Fatalf("unconfigured redeem = %d %s, want 503 add-on sign-in not configured", rec503.Code, rec503.Body)
	}

	fx := newAddonOrgFixture(t, addons, testAddonSharedToken)

	// Missing / wrong bearer -> 401.
	for _, bad := range []string{"", "wrong-secret", fx.memberToken, fx.botToken} {
		rec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", bad,
			api.OrgAddonRedeemRequest{AddonID: "example", Code: "whatever"})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("bearer %q redeem = %d %s, want 401", bad, rec.Code, rec.Body)
		}
	}

	// Correct bearer + fresh code -> 200 identity with handle, name, avatar_url, role, teams.
	// Verify owner, named admin, and regular member roles.
	for _, tc := range []struct {
		token    string
		handle   string
		wantRole string
		wantTeam bool
	}{
		{fx.ownerToken, "priya", "owner", false},
		{fx.adminToken, "alex", "admin", true},
		{fx.memberToken, "sam", "member", true},
	} {
		var minted api.OrgAddonCode
		fx.f.request(t, http.MethodPost, "/v1/addons/example/code", tc.token, nil, http.StatusOK, &minted)
		rec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
			api.OrgAddonRedeemRequest{AddonID: "example", Code: minted.Code})
		if rec.Code != http.StatusOK {
			t.Fatalf("redeem for %s = %d %s", tc.handle, rec.Code, rec.Body)
		}
		var ident api.OrgAddonRedeemResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &ident); err != nil {
			t.Fatal(err)
		}
		if ident.Handle != tc.handle || ident.Role != tc.wantRole || ident.Teams == nil {
			t.Fatalf("redeem for %s = %+v", tc.handle, ident)
		}
		if tc.wantTeam && !slices.Contains(ident.Teams, fx.team.ID) {
			t.Fatalf("redeem for %s missing team %q: %+v", tc.handle, fx.team.ID, ident.Teams)
		}
		// Second redeem of the same code -> 400 invalid_code.
		replay := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
			api.OrgAddonRedeemRequest{AddonID: "example", Code: minted.Code})
		if replay.Code != http.StatusBadRequest || !strings.Contains(replay.Body.String(), `"invalid_code"`) {
			t.Fatalf("replay redeem = %d %s, want 400 invalid_code", replay.Code, replay.Body)
		}
	}

	// Code older than 60s -> 400 invalid_code.
	var expCode api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.memberToken, nil, http.StatusOK, &expCode)
	fx.f.now = fx.f.now.Add(61 * time.Second)
	expRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
		api.OrgAddonRedeemRequest{AddonID: "example", Code: expCode.Code})
	if expRec.Code != http.StatusBadRequest || !strings.Contains(expRec.Body.String(), `"invalid_code"`) {
		t.Fatalf("expired redeem = %d %s, want 400 invalid_code", expRec.Code, expRec.Body)
	}

	// Code minted for add-on "example" redeemed with addon_id "other" -> 400 invalid_code.
	var wrongAddonCode api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.memberToken, nil, http.StatusOK, &wrongAddonCode)
	wrongAddonRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
		api.OrgAddonRedeemRequest{AddonID: "other", Code: wrongAddonCode.Code})
	if wrongAddonRec.Code != http.StatusBadRequest || !strings.Contains(wrongAddonRec.Body.String(), `"invalid_code"`) {
		t.Fatalf("wrong addon_id redeem = %d %s, want 400 invalid_code", wrongAddonRec.Code, wrongAddonRec.Body)
	}

	// Revoked session -> 400 invalid_code.
	var revCode api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.memberToken, nil, http.StatusOK, &revCode)
	var me api.Me
	fx.f.request(t, http.MethodGet, "/v1/me", fx.memberToken, nil, http.StatusOK, &me)
	fx.f.request(t, http.MethodDelete, "/v1/people/sam/sessions/"+me.SessionID, fx.ownerToken, nil, http.StatusOK, nil)
	revRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
		api.OrgAddonRedeemRequest{AddonID: "example", Code: revCode.Code})
	if revRec.Code != http.StatusBadRequest || !strings.Contains(revRec.Body.String(), `"invalid_code"`) {
		t.Fatalf("revoked session redeem = %d %s, want 400 invalid_code", revRec.Code, revRec.Body)
	}
}

// Fix item 3: Short CODEAF_ORG_ADDON_TOKEN (<32 chars) is treated as unset
// (503) with a startup log; failed bearer attempts are throttled per client
// address with 429 and logged with address + reason without secrets.
func TestOrgAddonRedeemHardeningShortTokenThrottleAndLogging(t *testing.T) {
	addons := []api.OrgAddon{{ID: "example", Name: "Example", URL: "https://addons.example.com"}}

	var startLogs bytes.Buffer
	savedLog := log.Writer()
	log.SetOutput(&startLogs)
	t.Cleanup(func() { log.SetOutput(savedLog) })

	shortSecret := "too-short-addon-token"
	fxShort := newAddonOrgFixture(t, addons, shortSecret)
	if !strings.Contains(startLogs.String(), "shorter than 32") {
		t.Fatalf("expected startup log for short token, got: %q", startLogs.String())
	}
	if strings.Contains(startLogs.String(), shortSecret) {
		t.Fatalf("startup log leaked short token: %q", startLogs.String())
	}
	rec503 := sendAddonRaw(fxShort.f.h, http.MethodPost, "/v1/addons/redeem", shortSecret,
		api.OrgAddonRedeemRequest{AddonID: "example", Code: "any"})
	if rec503.Code != http.StatusServiceUnavailable || !strings.Contains(rec503.Body.String(), "add-on sign-in not configured") {
		t.Fatalf("short token redeem = %d %s, want 503", rec503.Code, rec503.Body)
	}

	// Throttling per client address on failed bearer attempts + secret-free failure logs.
	fx := newAddonOrgFixture(t, addons, testAddonSharedToken)
	var redeemLogs bytes.Buffer
	log.SetOutput(&redeemLogs)

	const attackerAddr = "198.51.100.7:5555"
	const wrongBearer = "wrong-bearer-secret-never-log-me"
	const secretCode = "minted-code-never-log-me-1234567"

	for i := 0; i < addonRedeemAddrFailures; i++ {
		rec := sendAddonFrom(fx.f.h, attackerAddr, http.MethodPost, "/v1/addons/redeem", wrongBearer, "",
			api.OrgAddonRedeemRequest{AddonID: "example", Code: secretCode})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d from %s = %d %s, want 401", i+1, attackerAddr, rec.Code, rec.Body)
		}
	}
	// Next attempt from the same address is rate-limited (429).
	rec429 := sendAddonFrom(fx.f.h, attackerAddr, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken, "",
		api.OrgAddonRedeemRequest{AddonID: "example", Code: secretCode})
	if rec429.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt past limit = %d %s, want 429", rec429.Code, rec429.Body)
	}
	// A different client address is unaffected and can redeem normally.
	var minted api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.memberToken, nil, http.StatusOK, &minted)
	okRec := sendAddonFrom(fx.f.h, "203.0.113.9:4444", http.MethodPost, "/v1/addons/redeem", testAddonSharedToken, "",
		api.OrgAddonRedeemRequest{AddonID: "example", Code: minted.Code})
	if okRec.Code != http.StatusOK {
		t.Fatalf("other address redeem = %d %s, want 200", okRec.Code, okRec.Body)
	}

	logged := redeemLogs.String()
	if !strings.Contains(logged, "198.51.100.7") || !strings.Contains(logged, "invalid_bearer") || !strings.Contains(logged, "rate_limited") {
		t.Fatalf("expected address and reasons in failure logs, got:\n%s", logged)
	}
	for _, secret := range []string{wrongBearer, testAddonSharedToken, secretCode, minted.Code} {
		if strings.Contains(logged, secret) {
			t.Fatalf("redeem log leaked secret %q:\n%s", secret, logged)
		}
	}
}

// Fix item 8: Concurrent redeem of the same code grants exactly one 200; a
// removed member and a member failing teamAllows have their redeem refused.
func TestOrgAddonRedeemConcurrencyAndMemberRemoval(t *testing.T) {
	addons := []api.OrgAddon{{ID: "example", Name: "Example", URL: "https://addons.example.com"}}
	fx := newAddonOrgFixture(t, addons, testAddonSharedToken)

	// Concurrent redeem: 20 goroutines race on one code -> exactly one 200.
	var raceCode api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.memberToken, nil, http.StatusOK, &raceCode)
	const workers = 20
	results := make(chan int, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			rec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
				api.OrgAddonRedeemRequest{AddonID: "example", Code: raceCode.Code})
			results <- rec.Code
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	var okCount, badCount int
	for code := range results {
		switch code {
		case http.StatusOK:
			okCount++
		case http.StatusBadRequest:
			badCount++
		default:
			t.Errorf("unexpected concurrent redeem status %d", code)
		}
	}
	if okCount != 1 || badCount != workers-1 {
		t.Fatalf("concurrent redeem: ok=%d bad=%d, want 1 and %d", okCount, badCount, workers-1)
	}

	// Removed member -> redeem refused with 400 invalid_code.
	var removedCode api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.memberToken, nil, http.StatusOK, &removedCode)
	fx.f.request(t, http.MethodDelete, "/v1/people/sam/sessions", fx.ownerToken, nil, http.StatusOK, nil)
	removedRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
		api.OrgAddonRedeemRequest{AddonID: "example", Code: removedCode.Code})
	if removedRec.Code != http.StatusBadRequest || !strings.Contains(removedRec.Body.String(), `"invalid_code"`) {
		t.Fatalf("removed member redeem = %d %s, want 400 invalid_code", removedRec.Code, removedRec.Body)
	}

	// Member failing teamAllows -> redeem refused with 400 invalid_code.
	var teamCode api.OrgAddonCode
	fx.f.request(t, http.MethodPost, "/v1/addons/example/code", fx.adminToken, nil, http.StatusOK, &teamCode)
	fx.f.h.config.Team = []string{"priya"} // alex is no longer allowed by Team allowlist
	teamRec := sendAddonRaw(fx.f.h, http.MethodPost, "/v1/addons/redeem", testAddonSharedToken,
		api.OrgAddonRedeemRequest{AddonID: "example", Code: teamCode.Code})
	if teamRec.Code != http.StatusBadRequest || !strings.Contains(teamRec.Body.String(), `"invalid_code"`) {
		t.Fatalf("teamAllows-refused member redeem = %d %s, want 400 invalid_code", teamRec.Code, teamRec.Body)
	}
}
