package github

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/env"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

// ViaApp is how an organization server says it reads GitHub through a GitHub
// App installation: the installation, not any one person, decides which
// repositories the organization can list and read, and a GitHub owner changes
// that on GitHub.
const ViaApp = "app"

// appAPI is GitHub's REST root. A test points one App at a stand-in.
const appAPI = "https://api.github.com"

// appTokenSlack is how long before GitHub's own expiry an installation token
// is replaced, so no read starts with a token that ends in flight.
const appTokenSlack = 5 * time.Minute

// appInfoFresh is how long the installation's facts (its account, all or
// selected repositories) are reused before GitHub is asked again, so a change
// an owner makes on GitHub shows within minutes.
const appInfoFresh = 5 * time.Minute

// App is the organization server's GitHub App: its ID, its private key and,
// when it is installed on more than one account, the account to read.
type App struct {
	id    string
	key   *rsa.PrivateKey
	owner string
	api   string
	http  *http.Client
	now   func() time.Time

	// mint serialises the slow path, so a burst of reads after a token ends
	// mints one token, not one each.
	mint sync.Mutex

	mu      sync.Mutex
	token   string
	expires time.Time
	info    AppInstallation
	infoAt  time.Time
	// failed is GitHub's last refusal and when, kept briefly so a
	// misconfigured App costs GitHub two calls a while, not two per read.
	failed   error
	failedAt time.Time
}

// appFailureHeld is how long a refusal is answered from memory.
const appFailureHeld = 30 * time.Second

// AppInstallation is what the organization says about its GitHub App: whose
// account it is installed on, whether that is every repository or a chosen
// few, and where an owner of that account changes it.
type AppInstallation struct {
	ID          int64  `json:"-"`
	Name        string `json:"name"`
	Account     string `json:"account"`
	AccountType string `json:"account_type,omitempty"`
	// Selection is GitHub's word: "all" or "selected".
	Selection string `json:"selection"`
	ManageURL string `json:"manage_url,omitempty"`
}

// ErrAppNotInstalled is an App that is configured but installed nowhere yet.
var ErrAppNotInstalled error = appRefusal("the GitHub App is not installed on any account yet")

// appRefusal is GitHub's definite answer about the App's installation (none,
// not on the named account, suspended, several to choose from), as opposed to
// GitHub not answering.
type appRefusal string

func (r appRefusal) Error() string { return string(r) }

// AppRefused is whether err is GitHub saying no to the App (a wrong key, an
// installation that is gone, suspended or ambiguous), as opposed to GitHub not
// answering. Only a refusal ends what the organization already knew.
func AppRefused(err error) bool {
	var refusal appRefusal
	var status appStatus
	if errors.As(err, &refusal) {
		return true
	}
	return errors.As(err, &status) && (int(status) == http.StatusUnauthorized || int(status) == http.StatusNotFound || int(status) == http.StatusForbidden)
}

// AppFromEnv is the App the organization server's environment names, nil when
// it names none. CODEAF_GITHUB_APP_ID is the App's ID (or its client ID);
// CODEAF_GITHUB_APP_PRIVATE_KEY is its private key in PEM, or
// CODEAF_GITHUB_APP_PRIVATE_KEY_FILE a file holding it; CODEAF_GITHUB_APP_OWNER
// is the account to read when the App is installed on several.
func AppFromEnv() (*App, error) {
	id := strings.TrimSpace(env.Get("CODEAF_GITHUB_APP_ID"))
	key := env.Get("CODEAF_GITHUB_APP_PRIVATE_KEY")
	file := strings.TrimSpace(env.Get("CODEAF_GITHUB_APP_PRIVATE_KEY_FILE"))
	if id == "" && strings.TrimSpace(key) == "" && file == "" {
		return nil, nil
	}
	if strings.TrimSpace(key) == "" && file != "" {
		body, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("GitHub App private key: %w", err)
		}
		key = string(body)
	}
	if id == "" || strings.TrimSpace(key) == "" {
		return nil, errors.New("a GitHub App needs both CODEAF_GITHUB_APP_ID and its private key")
	}
	return NewApp(id, []byte(key), strings.TrimSpace(env.Get("CODEAF_GITHUB_APP_OWNER")))
}

// NewApp reads an App's private key: PKCS#1 as GitHub downloads it, or PKCS#8.
// A key pasted into one line with literal \n is read the same.
func NewApp(id string, pemKey []byte, owner string) (*App, error) {
	pemKey = bytes.ReplaceAll(bytes.TrimSpace(pemKey), []byte(`\n`), []byte("\n"))
	block, _ := pem.Decode(pemKey)
	if block == nil {
		return nil, errors.New("the GitHub App private key is not a PEM key")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = k
	} else if any, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		k, ok := any.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("the GitHub App private key is not an RSA key")
		}
		key = k
	} else {
		return nil, errors.New("the GitHub App private key cannot be read")
	}
	return &App{id: strings.TrimSpace(id), key: key, owner: strings.TrimSpace(owner), api: appAPI,
		http: &http.Client{Timeout: 20 * time.Second}, now: time.Now}, nil
}

// WithAPI points the App at another REST root, which is how a test serves it.
func (a *App) WithAPI(base string) *App {
	a.api = strings.TrimRight(base, "/")
	return a
}

// Identity names this App and the installation it reads without any secret,
// so a list read with one installation token is known again after the token
// rotates.
func (a *App) Identity() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return fmt.Sprintf("%x", sha256.Sum256([]byte("app:"+a.id+":"+strconv.FormatInt(a.info.ID, 10))))
}

// Token is a current installation access token, minted again shortly before
// GitHub's expiry. The installation is looked at again every few minutes even
// while the token lasts, so an App uninstalled on GitHub stops being used
// within minutes, not at the token's end.
func (a *App) Token(ctx context.Context) (string, error) {
	if token, ok := a.current(); ok {
		return token, nil
	}
	a.mint.Lock()
	defer a.mint.Unlock()
	if token, ok := a.current(); ok {
		return token, nil
	}
	info, err := a.Installation(ctx)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	if a.token != "" && a.info.ID == info.ID && a.now().Add(appTokenSlack).Before(a.expires) {
		token := a.token
		a.mu.Unlock()
		return token, nil
	}
	a.mu.Unlock()
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := a.call(ctx, http.MethodPost, "/app/installations/"+strconv.FormatInt(info.ID, 10)+"/access_tokens", &out); err != nil {
		if AppRefused(err) {
			a.forget()
		}
		return "", err
	}
	if out.Token == "" {
		return "", errors.New("GitHub gave the App no installation token")
	}
	forge.MarkInstallationToken(out.Token)
	a.mu.Lock()
	// A token minted for an installation that changed meanwhile is not kept.
	if a.info.ID == info.ID {
		a.token, a.expires = out.Token, out.ExpiresAt
	}
	a.mu.Unlock()
	return out.Token, nil
}

// current is the kept token while it lasts and the installation's facts are
// fresh.
func (a *App) current() (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	ok := a.token != "" && now.Add(appTokenSlack).Before(a.expires) && now.Sub(a.infoAt) < appInfoFresh
	return a.token, ok
}

// Installation is the account the App is installed on and how much of it the
// App reaches, read again every few minutes.
func (a *App) Installation(ctx context.Context) (AppInstallation, error) {
	a.mu.Lock()
	if a.info.ID != 0 && a.now().Sub(a.infoAt) < appInfoFresh {
		info := a.info
		a.mu.Unlock()
		return info, nil
	}
	if a.failed != nil && a.now().Sub(a.failedAt) < appFailureHeld {
		err := a.failed
		a.mu.Unlock()
		return AppInstallation{}, err
	}
	a.mu.Unlock()
	info, err := a.readInstallation(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		// GITHUB NOT ANSWERING IS NOT GITHUB SAYING NO. Known facts stay in use
		// through an outage; only a refusal (a wrong key, an uninstalled App)
		// ends them.
		if !AppRefused(err) && a.info.ID != 0 {
			return a.info, nil
		}
		a.failed, a.failedAt = err, a.now()
		a.token, a.expires, a.info, a.infoAt = "", time.Time{}, AppInstallation{}, time.Time{}
		return AppInstallation{}, err
	}
	if a.info.ID != info.ID {
		a.token, a.expires = "", time.Time{}
	}
	a.info, a.infoAt, a.failed = info, a.now(), nil
	return info, nil
}

// readInstallation asks GitHub for the App and the installation to read.
func (a *App) readInstallation(ctx context.Context) (AppInstallation, error) {
	var app struct {
		Name string `json:"name"`
	}
	if err := a.call(ctx, http.MethodGet, "/app", &app); err != nil {
		return AppInstallation{}, err
	}
	var rows []struct {
		ID      int64 `json:"id"`
		Account struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"account"`
		Selection   string     `json:"repository_selection"`
		HTMLURL     string     `json:"html_url"`
		SuspendedAt *time.Time `json:"suspended_at"`
	}
	if err := a.call(ctx, http.MethodGet, "/app/installations?per_page=100", &rows); err != nil {
		return AppInstallation{}, err
	}
	pick := -1
	for i, row := range rows {
		if a.owner != "" && strings.EqualFold(row.Account.Login, a.owner) {
			pick = i
		}
	}
	switch {
	case a.owner != "" && pick < 0:
		return AppInstallation{}, appRefusal("the GitHub App is not installed on " + a.owner)
	case a.owner == "" && len(rows) == 0:
		return AppInstallation{}, ErrAppNotInstalled
	case a.owner == "" && len(rows) > 1:
		return AppInstallation{}, appRefusal(fmt.Sprintf("the GitHub App is installed on %d accounts; set CODEAF_GITHUB_APP_OWNER to the one this organization reads", len(rows)))
	case a.owner == "":
		pick = 0
	}
	row := rows[pick]
	if row.SuspendedAt != nil {
		return AppInstallation{}, appRefusal(fmt.Sprintf("the GitHub App's installation on %s is suspended", row.Account.Login))
	}
	return AppInstallation{ID: row.ID, Name: app.Name, Account: row.Account.Login, AccountType: row.Account.Type,
		Selection: row.Selection, ManageURL: row.HTMLURL}, nil
}

func (a *App) forget() {
	a.mu.Lock()
	a.token, a.expires, a.infoAt = "", time.Time{}, time.Time{}
	a.mu.Unlock()
}

// appStatus is GitHub's HTTP answer to an App call that was not a success.
type appStatus int

func (s appStatus) Error() string {
	switch int(s) {
	case http.StatusUnauthorized:
		return "GitHub refused the App's key (check CODEAF_GITHUB_APP_ID and the private key)"
	case http.StatusForbidden:
		return "GitHub refused the App's request (403)"
	case http.StatusNotFound:
		return "GitHub does not know this App installation (404)"
	}
	return fmt.Sprintf("GitHub answered the App with %d", int(s))
}

// call is one App-authenticated request to a fixed GitHub path.
func (a *App) call(ctx context.Context, method, path string, out any) error {
	jwt, err := a.jwt()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, a.api+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("User-Agent", "codeaf-factory")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := a.http.Do(req)
	if err != nil {
		return errors.New("GitHub is unreachable for the App")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return appStatus(resp.StatusCode)
	}
	return json.Unmarshal(body, out)
}

// jwt is the App's own short proof, signed with its private key: issued a
// minute in the past for clock drift and good for nine minutes, under
// GitHub's ten.
func (a *App) jwt() (string, error) {
	now := a.now()
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(9 * time.Minute).Unix(), "iss": a.id})
	enc := base64.RawURLEncoding
	unsigned := enc.EncodeToString(head) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + enc.EncodeToString(sig), nil
}

// serverApp is the App this process's organization server reads through, set
// once at start ([UseApp]).
var serverApp atomic.Pointer[App]

// UseApp makes app the organization server's GitHub reader; nil turns it off.
func UseApp(app *App) { serverApp.Store(app) }

// ServerApp is the App [UseApp] set, or nil.
func ServerApp() *App { return serverApp.Load() }
