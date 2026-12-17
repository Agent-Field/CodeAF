package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func restartPWOrg(t *testing.T, o *pwOrg) {
	t.Helper()
	seam := o.h.seam
	o.h.Close()
	o.h = New(seam, o.cfg)
	t.Cleanup(o.h.Close)
}

func TestPersonalKeysWithoutHostedChats(t *testing.T) {
	o := newPWOrg(t)
	o.cfg.ServerKey = rigServerKey
	restartPWOrg(t, o)

	operator := o.signUp(o.operatorLink(), "santosh", pwOperator)
	member := o.signUp(o.invite(operator), "abir", pwAbir)

	w := o.do("GET", "/v1/org/scope", member, nil, "192.0.2.1:1234")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v1/org/scope = %d %s", w.Code, w.Body)
	}
	var scope api.OrgScope
	if err := json.Unmarshal(w.Body.Bytes(), &scope); err != nil {
		t.Fatal(err)
	}
	if !scope.PersonalKeys.Served || !slices.Equal(scope.PersonalKeys.Providers, []string{"openrouter", "github"}) {
		t.Fatalf("personal keys scope = %+v, want served with openrouter and github", scope.PersonalKeys)
	}

	const ghSecret = "ghp_test_abir_own_0007"
	w = o.do("PUT", "/v1/hosted/keys/github", member, map[string]string{"key": ghSecret}, "192.0.2.1:1234")
	if w.Code != http.StatusNoContent {
		t.Fatalf("PUT /v1/hosted/keys/github = %d %s", w.Code, w.Body)
	}

	w = o.do("GET", "/v1/hosted/keys", member, nil, "192.0.2.1:1234")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v1/hosted/keys = %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), ghSecret) {
		t.Fatalf("GET /v1/hosted/keys leaked the secret: %s", w.Body)
	}
	var listed struct {
		Keys []hostedKeyRow `json:"keys"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Keys) != 1 || listed.Keys[0].Provider != "github" || listed.Keys[0].Last4 != "0007" || listed.Keys[0].Source != store.PersonKeyOwn {
		t.Fatalf("listed keys = %+v", listed.Keys)
	}

	// Another member never sees abir's key.
	w = o.do("GET", "/v1/hosted/keys", operator, nil, "192.0.2.1:1234")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"keys":[]}` {
		t.Fatalf("other member GET /v1/hosted/keys = %d %s", w.Code, w.Body)
	}

	// memberGitHub and runnerGitHubAccess find the stored key without hosted chats.
	if got, err := o.h.memberGitHub("abir"); err != nil || got != ghSecret {
		t.Fatalf("memberGitHub(abir) = %q, %v; want %q", got, err, ghSecret)
	}
	if access, err := o.h.runnerGitHubAccess(); err != nil || !access["abir"] {
		t.Fatalf("runnerGitHubAccess = %v, %v; want abir", access, err)
	}

	// Storing an openrouter key does not change project chat payer or enable coding chat payer.
	w = o.do("PUT", "/v1/hosted/keys/openrouter", member, map[string]string{"key": "sk-or-test-abir-0001"}, "192.0.2.1:1234")
	if w.Code != http.StatusNoContent {
		t.Fatalf("PUT /v1/hosted/keys/openrouter = %d %s", w.Code, w.Body)
	}
	w = o.do("GET", "/v1/me/chat-payer", member, nil, "192.0.2.1:1234")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v1/me/chat-payer = %d %s", w.Code, w.Body)
	}
	var payer api.ChatPayer
	if err := json.Unmarshal(w.Body.Bytes(), &payer); err != nil {
		t.Fatal(err)
	}
	if payer.Key != api.ChatPayerKeyOrg {
		t.Fatalf("project chat payer = %q, want %q", payer.Key, api.ChatPayerKeyOrg)
	}
	if w = o.do("GET", "/v1/me/chat-payer?coding=1", member, nil, "192.0.2.1:1234"); w.Code != http.StatusNotImplemented {
		t.Fatalf("coding chat payer with hosted off = %d %s, want 501", w.Code, w.Body)
	}

	// DELETE removes the key and clears memberGitHub and runnerGitHubAccess.
	w = o.do("DELETE", "/v1/hosted/keys/github", member, nil, "192.0.2.1:1234")
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE /v1/hosted/keys/github = %d %s", w.Code, w.Body)
	}
	if got, err := o.h.memberGitHub("abir"); err != nil || got != "" {
		t.Fatalf("memberGitHub(abir) after delete = %q, %v; want empty", got, err)
	}
	if access, err := o.h.runnerGitHubAccess(); err != nil || access["abir"] {
		t.Fatalf("runnerGitHubAccess after delete = %v, %v; want abir absent", access, err)
	}

	// Removing a member forgets any remaining stored personal keys even when hosted chats are off.
	w = o.do("DELETE", "/v1/people/abir/sessions", operator, nil, "192.0.2.1:1234")
	if w.Code != http.StatusOK && w.Code != http.StatusNoContent {
		t.Fatalf("DELETE /v1/people/abir/sessions = %d %s", w.Code, w.Body)
	}
	if key, own, err := o.h.hostedKeyFor("abir", "openrouter"); err != nil || own || key != "" {
		t.Fatalf("removed member key survived: %q, %v, %v", key, own, err)
	}
}

func TestPersonalKeysWithoutHostedChatsNoServerKey(t *testing.T) {
	o := newPWOrg(t)
	operator := o.signUp(o.operatorLink(), "santosh", pwOperator)
	member := o.signUp(o.invite(operator), "abir", pwAbir)

	w := o.do("GET", "/v1/org/scope", member, nil, "192.0.2.1:1234")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v1/org/scope = %d %s", w.Code, w.Body)
	}
	var scope api.OrgScope
	if err := json.Unmarshal(w.Body.Bytes(), &scope); err != nil {
		t.Fatal(err)
	}
	if scope.PersonalKeys.Served {
		t.Fatalf("personal keys served without a server key: %+v", scope.PersonalKeys)
	}

	w = o.do("PUT", "/v1/hosted/keys/github", member, map[string]string{"key": "ghp_test_abir_0001"}, "192.0.2.1:1234")
	if w.Code != http.StatusConflict || errorOf(t, w.Body.Bytes()) != hostedKeysCannotKeep {
		t.Fatalf("PUT /v1/hosted/keys/github without server key = %d %s, want 409 %q", w.Code, w.Body, hostedKeysCannotKeep)
	}
	if _, err := os.Stat(filepath.Join(o.st.Root(), "person-keys.json")); !os.IsNotExist(err) {
		t.Fatalf("refused key left a file behind: %v", err)
	}

	w = o.do("PUT", "/v1/hosted/keys/unknown", member, map[string]string{"key": "ghp_test_abir_0001"}, "192.0.2.1:1234")
	if w.Code != http.StatusNotFound || errorOf(t, w.Body.Bytes()) != hostedKeysNoSuchKey {
		t.Fatalf("PUT /v1/hosted/keys/unknown = %d %s, want 404 %q", w.Code, w.Body, hostedKeysNoSuchKey)
	}

	w = o.do("GET", "/v1/hosted/keys", member, nil, "192.0.2.1:1234")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"keys":[]}` {
		t.Fatalf("GET /v1/hosted/keys without server key = %d %s", w.Code, w.Body)
	}

	w = o.do("DELETE", "/v1/hosted/keys/github", member, nil, "192.0.2.1:1234")
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE /v1/hosted/keys/github without server key = %d %s", w.Code, w.Body)
	}

	// Store a key with a valid server key, then verify CheckServerKey and wrong-key refusal without hosted config.
	o.cfg.ServerKey = rigServerKey
	restartPWOrg(t, o)
	if w := o.do("PUT", "/v1/hosted/keys/github", member, map[string]string{"key": "ghp_test_abir_0002"}, "192.0.2.1:1234"); w.Code != http.StatusNoContent {
		t.Fatalf("PUT with server key = %d %s", w.Code, w.Body)
	}
	if err := CheckServerKey(rigOtherServerKey, o.st); err == nil || err.Error() != serverKeyWrong {
		t.Fatalf("CheckServerKey(wrong) = %v, want %q", err, serverKeyWrong)
	}
	if err := CheckServerKey("", o.st); err == nil || err.Error() != serverKeyMissing {
		t.Fatalf("CheckServerKey(empty) = %v, want %q", err, serverKeyMissing)
	}
	if err := CheckServerKey("bad", o.st); err == nil || err.Error() != serverKeyForm {
		t.Fatalf("CheckServerKey(bad) = %v, want %q", err, serverKeyForm)
	}
	o.cfg.ServerKey = rigOtherServerKey
	restartPWOrg(t, o)
	if o.h.personalKeysServed() {
		t.Fatal("personalKeysServed = true with wrong server key")
	}
	if key, err := o.h.memberGitHub("abir"); key != "" || err == nil {
		t.Fatalf("memberGitHub with wrong key = %q, %v; want error", key, err)
	}
	if w := o.do("PUT", "/v1/hosted/keys/github", operator, map[string]string{"key": "ghp_test_santosh_0001"}, "192.0.2.1:1234"); w.Code != http.StatusConflict || errorOf(t, w.Body.Bytes()) != hostedKeysCannotKeep {
		t.Fatalf("PUT with wrong server key = %d %s", w.Code, w.Body)
	}
}

func TestPersonalKeysNotServedOnSoloOrAppHosted(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mode      string
		appHosted bool
	}{
		{name: "solo", mode: api.FactorySolo, appHosted: false},
		{name: "appHosted", mode: api.FactoryTeam, appHosted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			h := New(factory.Seam{}, Config{
				Mode:      tc.mode,
				AppHosted: tc.appHosted,
				ServerKey: rigServerKey,
				Store:     st,
			})
			defer h.Close()

			if h.personalKeysServed() {
				t.Fatalf("%s server reports personalKeysServed() == true", tc.name)
			}
			if key, own, err := h.hostedKeyFor("abir", "github"); key != "" || own || err != nil {
				t.Fatalf("%s hostedKeyFor = %q, %v, %v", tc.name, key, own, err)
			}
			for _, req := range []struct{ method, path, body string }{
				{http.MethodGet, "/v1/hosted/keys", ""},
				{http.MethodPut, "/v1/hosted/keys/github", `{"key":"ghp_test_solo_0001"}`},
				{http.MethodDelete, "/v1/hosted/keys/github", ""},
			} {
				r := httptest.NewRequest(req.method, req.path, strings.NewReader(req.body))
				w := httptest.NewRecorder()
				h.mux.ServeHTTP(w, r)
				if w.Code != http.StatusNotFound {
					t.Errorf("%s %s %s = %d, want 404 (not mounted)", tc.name, req.method, req.path, w.Code)
				}
			}
		})
	}
}

func TestPersonalKeysGuestRefusedWithoutHostedChats(t *testing.T) {
	o := newInviteOrg(t)
	cfg := o.f.h.config
	cfg.ServerKey = rigServerKey
	seam := o.f.h.seam
	o.f.h.Close()
	o.f.h = New(seam, cfg)
	t.Cleanup(o.f.h.Close)

	priya := signInHandle(t, o.f.h, o.g, &o.f.now, "priya", o.f.cfg.AccessToken)
	_, gate := o.invite(t, priya, api.InviteNew{Name: "Vera", Guest: true, Workstreams: []string{o.summit.ID}}, 201)
	vera := signInHandle(t, o.f.h, o.g, &o.f.now, "vera", gate)

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/v1/hosted/keys", ""},
		{http.MethodPut, "/v1/hosted/keys/github", `{"key":"ghp_test_guest_0001"}`},
		{http.MethodDelete, "/v1/hosted/keys/github", ""},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+vera)
		if o.f.h.guestRouteAllowed(r) {
			t.Errorf("guest allowed on %s %s", tc.method, tc.path)
		}
		if got := identityRequest(o.f.h, tc.method, tc.path, tc.body, vera, nil); got.Code != http.StatusForbidden {
			t.Errorf("%s %s as guest = %d %s, want 403", tc.method, tc.path, got.Code, got.Body)
		}
	}
}
