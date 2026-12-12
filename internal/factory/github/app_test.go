package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// appStandIn is GitHub's App API as an organization server meets it: the App,
// its installations and a token mint, checking each request's App proof.
type appStandIn struct {
	t             *testing.T
	key           *rsa.PublicKey
	id            string
	installations string
	mu            sync.Mutex
	mints         int
	reads         int
	down          bool
	now           func() time.Time
}

func (s *appStandIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.verify(r)
	s.mu.Lock()
	down := s.down
	if r.Method == http.MethodGet {
		s.reads++
	}
	s.mu.Unlock()
	if down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/app":
		fmt.Fprint(w, `{"name":"Agent-Field WorkAF","slug":"agent-field-workaf"}`)
	case r.Method == http.MethodGet && r.URL.Path == "/app/installations":
		fmt.Fprint(w, s.installations)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/app/installations/") && strings.HasSuffix(r.URL.Path, "/access_tokens"):
		s.mu.Lock()
		s.mints++
		n := s.mints
		s.mu.Unlock()
		fmt.Fprintf(w, `{"token":"ghs_installation%d","expires_at":%q}`, n, s.now().Add(time.Hour).UTC().Format(time.RFC3339))
	default:
		http.NotFound(w, r)
	}
}

// verify checks the App's proof the way GitHub does: RS256 over header and
// claims with the App's key, issued for this App, inside ten minutes.
func (s *appStandIn) verify(r *http.Request) {
	s.t.Helper()
	parts := strings.Split(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
	if len(parts) != 3 {
		s.t.Errorf("%s %s: no App proof", r.Method, r.URL.Path)
		return
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(s.key, crypto.SHA256, sum[:], sig); err != nil {
		s.t.Errorf("%s %s: App proof not signed by the App's key", r.Method, r.URL.Path)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Iss string `json:"iss"`
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
	}
	_ = json.Unmarshal(raw, &claims)
	if claims.Iss != s.id || claims.Exp-claims.Iat > 600 || claims.Exp <= s.now().Unix() {
		s.t.Errorf("%s %s: App proof claims %+v", r.Method, r.URL.Path, claims)
	}
}

func appKeyPEM(t *testing.T, pkcs8 bool) (*rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if pkcs8 {
		der, _ := x509.MarshalPKCS8PrivateKey(key)
		return key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	}
	return key, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

const oneInstallation = `[{"id":7,"account":{"login":"Agent-Field","type":"Organization"},"repository_selection":"selected","html_url":"https://github.com/organizations/Agent-Field/settings/installations/7"}]`

func newStandInApp(t *testing.T, installations, owner string) (*App, *appStandIn, *time.Time) {
	t.Helper()
	key, raw := appKeyPEM(t, false)
	clock := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	stand := &appStandIn{t: t, key: &key.PublicKey, id: "123456", installations: installations, now: func() time.Time { return clock }}
	server := httptest.NewServer(stand)
	t.Cleanup(server.Close)
	app, err := NewApp("123456", raw, owner)
	if err != nil {
		t.Fatal(err)
	}
	app.WithAPI(server.URL).now = func() time.Time { return clock }
	stand.now = func() time.Time { return clock }
	return app, stand, &clock
}

func TestAppMintsOneInstallationTokenAndRenewsItBeforeGitHubEndsIt(t *testing.T) {
	app, stand, clock := newStandInApp(t, oneInstallation, "")
	ctx := context.Background()
	first, err := app.Token(ctx)
	if err != nil || first != "ghs_installation1" {
		t.Fatalf("first token = %q, %v", first, err)
	}
	*clock = clock.Add(30 * time.Minute)
	if again, _ := app.Token(ctx); again != first || stand.mints != 1 {
		t.Fatalf("a token with half an hour left was minted again: %q after %d mints", again, stand.mints)
	}
	*clock = clock.Add(26 * time.Minute)
	if next, _ := app.Token(ctx); next != "ghs_installation2" {
		t.Fatalf("a token four minutes from its end was kept: %q", next)
	}
	info, err := app.Installation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := AppInstallation{ID: 7, Name: "Agent-Field WorkAF", Account: "Agent-Field", AccountType: "Organization", Selection: "selected",
		ManageURL: "https://github.com/organizations/Agent-Field/settings/installations/7"}
	if info != want {
		t.Fatalf("installation = %+v, want %+v", info, want)
	}
}

func TestAppIdentityOutlivesItsRotatingTokens(t *testing.T) {
	app, _, clock := newStandInApp(t, oneInstallation, "")
	ctx := context.Background()
	if _, err := app.Token(ctx); err != nil {
		t.Fatal(err)
	}
	before := app.Identity()
	*clock = clock.Add(2 * time.Hour)
	if _, err := app.Token(ctx); err != nil {
		t.Fatal(err)
	}
	if after := app.Identity(); after != before || strings.Contains(after, "ghs_") {
		t.Fatalf("identity changed with the token or holds it: %q then %q", before, after)
	}
}

func TestAppSaysWhichInstallationItCannotChoose(t *testing.T) {
	two := `[{"id":7,"account":{"login":"Agent-Field"},"repository_selection":"all"},{"id":8,"account":{"login":"someone"},"repository_selection":"all"}]`
	for _, tc := range []struct {
		name, installations, owner, want string
	}{
		{"none", `[]`, "", "not installed on any account"},
		{"several", two, "", "set CODEAF_GITHUB_APP_OWNER"},
		{"not the named owner", oneInstallation, "other-org", "not installed on other-org"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, stand, _ := newStandInApp(t, tc.installations, tc.owner)
			_, err := app.Token(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if stand.mints != 0 {
				t.Fatalf("minted a token without a chosen installation")
			}
		})
	}
	app, _, _ := newStandInApp(t, two, "agent-field")
	if info, err := app.Installation(context.Background()); err != nil || info.ID != 7 {
		t.Fatalf("named owner (any case) = %+v, %v", info, err)
	}
}

func TestNewAppReadsTheKeyAsGitHubGivesItOrPastedOnOneLine(t *testing.T) {
	_, pkcs1 := appKeyPEM(t, false)
	_, pkcs8 := appKeyPEM(t, true)
	oneLine := strings.ReplaceAll(strings.TrimSpace(string(pkcs1)), "\n", `\n`)
	for name, raw := range map[string][]byte{"pkcs1": pkcs1, "pkcs8": pkcs8, "one line": []byte(oneLine)} {
		if _, err := NewApp("1", raw, ""); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NewApp("1", []byte("not a key"), ""); err == nil {
		t.Error("a key that is not PEM was accepted")
	}
}

func TestAppFromEnvNeedsTheIDAndTheKeyTogether(t *testing.T) {
	_, raw := appKeyPEM(t, false)
	file := filepath.Join(t.TempDir(), "app.pem")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	clear := func() {
		for _, name := range []string{"CODEAF_GITHUB_APP_ID", "CODEAF_GITHUB_APP_PRIVATE_KEY", "CODEAF_GITHUB_APP_PRIVATE_KEY_FILE", "CODEAF_GITHUB_APP_OWNER"} {
			t.Setenv(name, "")
		}
	}
	clear()
	if app, err := AppFromEnv(); app != nil || err != nil {
		t.Fatalf("no App named: %v, %v", app, err)
	}
	t.Setenv("CODEAF_GITHUB_APP_ID", "123")
	if _, err := AppFromEnv(); err == nil {
		t.Fatal("an App ID without a key was accepted")
	}
	t.Setenv("CODEAF_GITHUB_APP_PRIVATE_KEY_FILE", file)
	t.Setenv("CODEAF_GITHUB_APP_OWNER", "Agent-Field")
	app, err := AppFromEnv()
	if err != nil || app == nil || app.owner != "Agent-Field" {
		t.Fatalf("ID and key file: %v, %v", app, err)
	}
}

func TestAConfiguredAppIsTheServersGitHubBeforeAnyShellTokenOrGrant(t *testing.T) {
	t.Setenv("GH_TOKEN", "ghp_shell")
	profile := t.TempDir()
	path := GrantPath(filepath.Join(profile, "tokens.json"))
	if err := SaveReadGrant(path, ReadGrant{Token: "grant", Login: "owner", GrantedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	app, _, _ := newStandInApp(t, oneInstallation, "")
	UseApp(app)
	t.Cleanup(func() { UseApp(nil) })
	token, via, err := ReadTokenAt(context.Background(), profile, path)
	if err != nil || token != "ghs_installation1" || via != ViaApp {
		t.Fatalf("ReadTokenAt = %q, %q, %v", token, via, err)
	}
	// An App GitHub refuses never falls back to the shell token or the grant.
	broken, _, _ := newStandInApp(t, `[]`, "")
	UseApp(broken)
	token, via, err = ReadTokenAt(context.Background(), profile, path)
	if err == nil || token != "" || via != ViaApp {
		t.Fatalf("a refused App fell back: %q, %q, %v", token, via, err)
	}
}

func TestABurstOfReadsAfterATokenEndsMintsOneToken(t *testing.T) {
	app, stand, _ := newStandInApp(t, oneInstallation, "")
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := app.Token(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if stand.mints != 1 {
		t.Fatalf("20 reads at once minted %d tokens", stand.mints)
	}
}

func TestAnOutageKeepsWhatTheAppKnewAndARefusalIsHeldBriefly(t *testing.T) {
	app, stand, clock := newStandInApp(t, oneInstallation, "")
	ctx := context.Background()
	if _, err := app.Token(ctx); err != nil {
		t.Fatal(err)
	}
	stand.mu.Lock()
	stand.down = true
	stand.mu.Unlock()
	*clock = clock.Add(6 * time.Minute)
	if info, err := app.Installation(ctx); err != nil || info.Account != "Agent-Field" {
		t.Fatalf("GitHub not answering ended what the App knew: %+v, %v", info, err)
	}
	if token, err := app.Token(ctx); err != nil || token != "ghs_installation1" {
		t.Fatalf("GitHub not answering ended a live token: %q, %v", token, err)
	}
	// Uninstalled on GitHub: noticed within minutes, and asked about at most
	// twice every half minute while it stays so.
	stand.mu.Lock()
	stand.down, stand.installations = false, `[]`
	stand.mu.Unlock()
	*clock = clock.Add(6 * time.Minute)
	if _, err := app.Token(ctx); err == nil || !AppRefused(err) {
		t.Fatalf("an uninstalled App kept reading: %v", err)
	}
	stand.mu.Lock()
	before := stand.reads
	stand.mu.Unlock()
	for range 10 {
		_, _ = app.Token(ctx)
	}
	if stand.reads != before {
		t.Fatalf("a refusal was asked again %d times inside half a minute", stand.reads-before)
	}
	*clock = clock.Add(31 * time.Second)
	_, _ = app.Token(ctx)
	if stand.reads == before {
		t.Fatal("a refusal was never asked about again")
	}
}

func TestASuspendedInstallationIsRefusedInWords(t *testing.T) {
	app, stand, _ := newStandInApp(t, `[{"id":7,"account":{"login":"Agent-Field"},"repository_selection":"all","suspended_at":"2026-12-01T00:00:00Z"}]`, "")
	_, err := app.Token(context.Background())
	if err == nil || !strings.Contains(err.Error(), "suspended") || !AppRefused(err) || stand.mints != 0 {
		t.Fatalf("suspended installation: %v after %d mints", err, stand.mints)
	}
}
