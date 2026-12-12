package serve

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

// serveStandInApp is a GitHub App GitHub knows, installed as installations says.
func serveStandInApp(t *testing.T, installations string) *factorygithub.App {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/app":
			fmt.Fprint(w, `{"name":"Agent-Field WorkAF"}`)
		case r.URL.Path == "/app/installations":
			fmt.Fprint(w, installations)
		case strings.HasSuffix(r.URL.Path, "/access_tokens"):
			fmt.Fprintf(w, `{"token":"ghs_secret_installation","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	app, err := factorygithub.NewApp("123", raw, "")
	if err != nil {
		t.Fatal(err)
	}
	return app.WithAPI(srv.URL)
}

// GET /v1/github says the organization's GitHub App: whose account it is
// installed on, all or chosen repositories, where to change that, and, while
// GitHub refuses it, why, in a 200 the owner can read. No token leaves.
func TestGitHubStatusSaysTheOrganizationsAppAndWhatIsWrongWithIt(t *testing.T) {
	f := peopleV2Setup(t, api.FactoryTeam)
	g := &fakeGitHub{t: t, login: "owner"}
	f.h.config.GitHubClientID, f.h.config.GitHubHTTPClient = "client", g.client()
	row, err := tokens.Mint()
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Add(f.cfg.TokensPath, row); err != nil {
		t.Fatal(err)
	}
	owner := signInHandle(t, f.h, g, &f.now, "owner", row.Token)
	t.Cleanup(func() { factorygithub.UseApp(nil) })

	var body struct {
		App *struct {
			Name      string `json:"name"`
			Account   string `json:"account"`
			Selection string `json:"selection"`
			ManageURL string `json:"manage_url"`
			Problem   string `json:"problem"`
		} `json:"app"`
	}
	f.request(t, "GET", "/v1/github", owner, nil, 200, &body)
	if body.App != nil {
		t.Fatalf("an organization with no App said one: %+v", body.App)
	}

	factorygithub.UseApp(serveStandInApp(t, `[]`))
	f.request(t, "GET", "/v1/github", owner, nil, 200, &body)
	if body.App == nil || !strings.Contains(body.App.Problem, "not installed") {
		t.Fatalf("an App installed nowhere: %+v", body.App)
	}

	factorygithub.UseApp(serveStandInApp(t, `[{"id":7,"account":{"login":"Agent-Field","type":"Organization"},"repository_selection":"selected","html_url":"https://github.com/organizations/Agent-Field/settings/installations/7"}]`))
	body.App = nil
	raw := f.request(t, "GET", "/v1/github", owner, nil, 200, &body)
	if body.App == nil || body.App.Account != "Agent-Field" || body.App.Selection != "selected" || body.App.Name != "Agent-Field WorkAF" ||
		body.App.ManageURL != "https://github.com/organizations/Agent-Field/settings/installations/7" || body.App.Problem != "" {
		t.Fatalf("installed App: %+v", body.App)
	}
	if strings.Contains(raw, "ghs_") {
		t.Fatal("the GitHub status exposed the installation token")
	}
	var link struct {
		Login string `json:"login"`
		Via   string `json:"via"`
	}
	f.request(t, "GET", "/v1/github", owner, nil, 200, &link)
	if link.Login != "Agent-Field" || link.Via != "app" {
		t.Fatalf("the connection with an App is %+v", link)
	}
	// A grant would never be read while there is an App: it is refused in words.
	refused := f.request(t, "PUT", "/v1/github/grant", owner, map[string]string{"token": "github-access-secret"}, 409, nil)
	if !strings.Contains(refused, "GitHub App") {
		t.Fatalf("grant with an App: %s", refused)
	}
}
