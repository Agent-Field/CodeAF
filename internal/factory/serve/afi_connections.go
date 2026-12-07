package serve

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

const afiOAuthCallbackPath = "/v1/afi/sources/oauth/callback"

type AfiSourceConfig struct {
	RedirectOrigin string
	Key            string
	GoogleID       string
	GoogleSecret   string
	SlackID        string
	SlackSecret    string
	HTTPClient     *http.Client
}

type afiOAuthFlow struct {
	viewer, source, verifier, code string
	rev                            int
	expires                        time.Time
}

type afiOAuthState struct {
	mu    sync.Mutex
	flows map[string]afiOAuthFlow
}

var (
	errAfiGrant      = errors.New("the viewer has no matching source connection")
	errAfiSourceRead = errors.New("the source could not be read with this connection")
)

func (h *Handler) afiOAuthConfig(source string) (oauth2.Config, bool) {
	c := h.config.AfiSources
	address := c.RedirectOrigin
	if address == "" {
		address = h.config.Address
	}
	origin, err := normalizeGitOrigin(address)
	key, keyErr := parseServerKey(c.Key)
	wipe(key)
	if keyErr != nil || err != nil || !strings.HasPrefix(origin, "https://") {
		return oauth2.Config{}, false
	}
	out := oauth2.Config{RedirectURL: origin + afiOAuthCallbackPath}
	switch source {
	case "mail", "calendar", orgDriveSource:
		out.ClientID, out.ClientSecret = c.GoogleID, c.GoogleSecret
		out.Endpoint = oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token"}
		scope := "gmail.metadata"
		switch source {
		case "calendar":
			scope = "calendar.events.readonly"
		case orgDriveSource:
			// The organization Library's Drive folder (org_learning_drive.go):
			// read only, never written.
			scope = "drive.readonly"
		}
		out.Scopes = []string{"https://www.googleapis.com/auth/" + scope}
	case "slack", orgSlackPeopleSource:
		out.ClientID, out.ClientSecret = c.SlackID, c.SlackSecret
		out.Endpoint = oauth2.Endpoint{AuthURL: "https://slack.com/oauth/v2/authorize", TokenURL: "https://slack.com/api/oauth.v2.access"}
		out.Scopes = []string{"search:read"}
		if source == orgSlackPeopleSource {
			// The operator's invite suggestions (people_invite_suggest.go):
			// the workspace's member list and emails, read only.
			out.Scopes = []string{"users:read", "users:read.email"}
		}
	default:
		return out, false
	}
	return out, out.ClientID != "" && out.ClientSecret != ""
}

func (h *Handler) afiConnectionRoutes() {
	h.route("/v1/afi/sources/connect", map[string]http.HandlerFunc{http.MethodPost: h.afiConnectionWrite})
	h.route("/v1/afi/sources/connect/finish", map[string]http.HandlerFunc{http.MethodPost: h.afiConnectionWrite})
	h.route("/v1/afi/sources/connection", map[string]http.HandlerFunc{http.MethodDelete: h.afiConnectionWrite})
}

func (h *Handler) afiConnectionWrite(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.afiViewer(w, r)
	if !ok {
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body factory.AfiConnectionRequest
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Space != "org" || !afiOAuthSource(body.Source) && body.Source != orgDriveSource && body.Source != orgSlackPeopleSource {
		h.fail(w, 422, "select mail, calendar, Slack or Drive in org space")
		return
	}
	config, ready := h.afiOAuthConfig(body.Source)
	if r.Method != http.MethodDelete && !ready {
		h.fail(w, 409, "the organization has not configured this source connection")
		return
	}
	if r.Method == http.MethodDelete {
		grant, err := h.saveAfiGrant(viewer.Handle, body.Source, body.ID, rev, nil, nil)
		h.afiGrantReply(w, afiGrantView(grant, ready), err)
		return
	}
	rows, err := h.config.Store.AfiViewers()
	if h.failed(w, err) {
		return
	}
	if rows[viewer.Handle].Connections[body.Source].Rev != rev {
		h.afiReply(w, nil, errAfiRevision)
		return
	}
	if r.URL.Path == "/v1/afi/sources/connect" {
		h.afiStartOAuth(w, viewer.Handle, body.Source, rev, config)
		return
	}
	flow, ok := h.afiTakeOAuth(body.Receipt, viewer.Handle, body.Source, rev)
	if !ok {
		h.afiGrantReply(w, nil, errAfiGrant)
		return
	}
	token, scopes, err := h.afiExchange(r.Context(), config, flow.source, url.Values{
		"grant_type": {"authorization_code"}, "code": {flow.code}, "redirect_uri": {config.RedirectURL},
		"code_verifier": {flow.verifier},
	}, nil)
	if err != nil {
		h.fail(w, 502, "the source did not grant the requested read access")
		return
	}
	grant, err := h.saveAfiGrant(viewer.Handle, body.Source, "", rev, &token, scopes)
	h.afiGrantReply(w, afiGrantView(grant, ready), err)
}

// slackSource is a source granted as a Slack user token.
func slackSource(source string) bool {
	return source == "slack" || source == orgSlackPeopleSource
}

func afiOAuthSource(source string) bool {
	return source == "mail" || source == "calendar" || source == "slack"
}

func (h *Handler) afiStartOAuth(w http.ResponseWriter, viewer, source string, rev int, config oauth2.Config) {
	now := h.clock()
	flow := afiOAuthFlow{viewer: viewer, source: source, verifier: oauth2.GenerateVerifier(), rev: rev, expires: now.Add(10 * time.Minute)}
	state := rand.Text()
	h.afiOAuth.mu.Lock()
	if h.afiOAuth.flows == nil {
		h.afiOAuth.flows = map[string]afiOAuthFlow{}
	}
	for id, row := range h.afiOAuth.flows {
		if !now.Before(row.expires) || row.viewer == viewer && row.source == source {
			delete(h.afiOAuth.flows, id)
		}
	}
	if len(h.afiOAuth.flows) >= 256 {
		h.afiOAuth.mu.Unlock()
		h.fail(w, 429, "too many pending source connections")
		return
	}
	h.afiOAuth.flows[state] = flow
	h.afiOAuth.mu.Unlock()
	options := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(flow.verifier), oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent")}
	if slackSource(source) {
		userScope := strings.Join(config.Scopes, ",")
		config.Scopes = nil
		options = []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("user_scope", userScope)}
	}
	h.write(w, 200, factory.AfiConnectStart{URL: config.AuthCodeURL(state, options...), ExpiresAt: flow.expires})
}

// The browser sees only a one-use receipt. The signed-in desk must redeem it
// before the engine exchanges the code or installs a credential.
func (h *Handler) afiOAuthCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	query := r.URL.Query()
	state, code := query.Get("state"), query.Get("code")
	h.afiOAuth.mu.Lock()
	flow, ok := h.afiOAuth.flows[state]
	if !ok || flow.code != "" || !h.clock().Before(flow.expires) || code == "" || len(code) > 4096 {
		h.afiOAuth.mu.Unlock()
		http.Error(w, "This source approval is unavailable. Start again from Afi.", 400)
		return
	}
	delete(h.afiOAuth.flows, state)
	receipt := rand.Text()
	flow.code = code
	h.afiOAuth.flows[receipt] = flow
	h.afiOAuth.mu.Unlock()
	_, _ = io.WriteString(w, "Return to Afi and enter this connection receipt:\n\n"+receipt+"\n")
}

func (h *Handler) afiTakeOAuth(receipt, viewer, source string, rev int) (afiOAuthFlow, bool) {
	h.afiOAuth.mu.Lock()
	defer h.afiOAuth.mu.Unlock()
	flow, ok := h.afiOAuth.flows[receipt]
	if !ok || flow.viewer != viewer || flow.source != source || flow.rev != rev ||
		flow.code == "" || !h.clock().Before(flow.expires) {
		return afiOAuthFlow{}, false
	}
	delete(h.afiOAuth.flows, receipt)
	return flow, true
}

func (h *Handler) afiGrantReply(w http.ResponseWriter, body any, err error) {
	if errors.Is(err, errAfiGrant) {
		h.fail(w, 404, errAfiGrant.Error())
		return
	}
	h.afiReply(w, body, err)
}

func afiGrantView(grant store.AfiSourceGrant, ready bool) factory.AfiConnection {
	return factory.AfiConnection{ID: grant.ID, Rev: grant.Rev, Ready: ready, Connected: grant.ID != "", ReadScopes: nonNil(grant.Scopes), Account: grant.Account}
}

func (h *Handler) saveAfiGrant(owner, source, id string, rev int, token *store.AfiSourceToken, scopes []string) (store.AfiSourceGrant, error) {
	var out store.AfiSourceGrant
	err := h.config.Store.EditAfi(owner, func(state *store.AfiViewer) error {
		current := state.Connections[source]
		if current.Rev != rev {
			return errAfiRevision
		}
		out.Rev = rev + 1
		if token == nil {
			if id == "" || current.ID != id {
				return errAfiGrant
			}
		} else {
			key, err := parseServerKey(h.config.AfiSources.Key)
			if err != nil {
				return errAfiGrant
			}
			defer wipe(key)
			out.ID, out.Scopes = rand.Text(), scopes
			if err := out.Seal(key, owner, source, *token); err != nil {
				return err
			}
		}
		if state.Connections == nil {
			state.Connections = map[string]store.AfiSourceGrant{}
		}
		state.Connections[source] = out
		if watch, ok := state.Sources[source]; ok {
			watch.Watch = false
			watch.ConnectionID = ""
			watch.Rev++
			watch.SyncedAt = time.Time{}
			watch.Error = ""
			state.Sources[source] = watch
		}
		return nil
	})
	return out, err
}

type afiOAuthTokenReply struct {
	Access  string              `json:"access_token"`
	Refresh string              `json:"refresh_token"`
	Expires int                 `json:"expires_in"`
	Scope   string              `json:"scope"`
	Error   string              `json:"error"`
	OK      bool                `json:"ok"`
	User    *afiOAuthTokenReply `json:"authed_user"`
}

func (h *Handler) afiExchange(ctx context.Context, cfg oauth2.Config, source string, data url.Values, oldScopes []string) (store.AfiSourceToken, []string, error) {
	data.Set("client_id", cfg.ClientID)
	data.Set("client_secret", cfg.ClientSecret)
	if slackSource(source) {
		data.Del("code_verifier")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Endpoint.TokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return store.AfiSourceToken{}, nil, errAfiSourceRead
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out afiOAuthTokenReply
	if err := h.afiSourceJSON(req, &out); err != nil || out.Error != "" || slackSource(source) && !out.OK {
		return store.AfiSourceToken{}, nil, errAfiSourceRead
	}
	if slackSource(source) && data.Get("grant_type") == "authorization_code" {
		if out.User == nil {
			return store.AfiSourceToken{}, nil, errAfiSourceRead
		}
		out = *out.User
	}
	scopes := strings.FieldsFunc(out.Scope, func(r rune) bool { return r == ' ' || r == ',' })
	if len(scopes) == 0 {
		scopes = oldScopes
		if len(scopes) == 0 && !slackSource(source) {
			scopes = cfg.Scopes
		}
	}
	if out.Access == "" || !slices.Contains(scopes, cfg.Scopes[0]) {
		return store.AfiSourceToken{}, nil, errAfiSourceRead
	}
	token := store.AfiSourceToken{Access: out.Access, Refresh: out.Refresh}
	if out.Expires > 0 && out.Expires <= 366*24*60*60 {
		token.Expiry = h.clock().Add(time.Duration(out.Expires) * time.Second)
	}
	return token, []string{cfg.Scopes[0]}, nil
}

func (h *Handler) afiSourceJSON(req *http.Request, out any) error {
	body, err := h.afiSourceBody(req, 1<<20)
	if err != nil || json.Unmarshal(body, out) != nil {
		return errAfiSourceRead
	}
	return nil
}

// afiSourceBody performs one source read and returns at most limit bytes of
// a 200 answer; a longer answer is refused, not cut.
func (h *Handler) afiSourceBody(req *http.Request, limit int64) ([]byte, error) {
	client := http.Client{}
	if h.config.AfiSources.HTTPClient != nil {
		client = *h.config.AfiSources.HTTPClient
	}
	client.Timeout = 8 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return nil, errAfiSourceRead
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errAfiSourceRead
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		return nil, errAfiSourceRead
	}
	return body, nil
}
