package github

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const ViaSharedApp = "shared_app"
const RefreshBefore = 5 * time.Minute

// The server owns one home. Serialize replacements with renewal because a
// successful exchange invalidates the old refresh token immediately.
var grantMu sync.Mutex

func (g ReadGrant) Identity() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(ViaSharedApp+"\x00"+g.ClientID+"\x00"+g.Login+"\x00"+g.SessionID)))
}

var ErrGrantExpired = errors.New("GitHub read access expired")
var errRefreshUnavailable = errors.New("GitHub renewal is temporarily unavailable")

// CurrentGrant is shared by the poller, setup and the originating session.
// A refused grant remains as a receipt so no broader credential takes over.
func CurrentGrant(ctx context.Context, path string, client http.Client, now time.Time) (ReadGrant, error) {
	grantMu.Lock()
	defer grantMu.Unlock()
	g, err := LoadReadGrant(path)
	if err != nil || g.ClientID == "" {
		return g, err
	}
	if g.Expired {
		return g, ErrGrantExpired
	}
	if now.Before(g.Expires.Add(-RefreshBefore)) {
		return g, nil
	}
	if !g.RefreshExpires.IsZero() && !now.Before(g.RefreshExpires) {
		err = ErrGrantExpired
	} else {
		err = g.renew(ctx, client, now)
	}
	if errors.Is(err, ErrGrantExpired) {
		g.Expired = true
		g.Token, g.Refresh = "", ""
	} else if err != nil {
		if now.Before(g.Expires) {
			return g, nil
		}
		return ReadGrant{}, err
	}
	if saveErr := saveReadGrant(path, g); saveErr != nil {
		return ReadGrant{}, saveErr
	}
	return g, err
}

// DeviceExchange accepts both expiring tokens and tokens without deadlines.
type DeviceExchange struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresIn        int    `json:"expires_in"`
	RefreshExpiresIn int    `json:"refresh_token_expires_in"`
	Scope            string `json:"scope"`
	Error            string `json:"error"`
}

// RefreshDevice exchanges a rotating device credential with the public
// client ID alone. GitHub's response body must never become an error.
func RefreshDevice(ctx context.Context, client http.Client, id, refresh string) (DeviceExchange, error) {
	form := url.Values{"client_id": {id}, "grant_type": {"refresh_token"}, "refresh_token": {refresh}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://github.com/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return DeviceExchange{}, errRefreshUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if client.Timeout == 0 {
		client.Timeout = deviceTimeout
	}
	resp, err := client.Do(req)
	if err != nil {
		return DeviceExchange{}, errRefreshUnavailable
	}
	defer resp.Body.Close()
	var pair DeviceExchange
	if resp.StatusCode >= 500 || resp.StatusCode == 429 || resp.StatusCode == 403 && (resp.Header.Get("Retry-After") != "" || resp.Header.Get("X-RateLimit-Remaining") == "0") {
		return DeviceExchange{}, errRefreshUnavailable
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&pair)
	switch pair.Error {
	case "bad_refresh_token", "expired_token", "invalid_grant", "access_denied", "revoked_token", "invalid_refresh_token":
		return DeviceExchange{}, ErrGrantExpired
	}
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return DeviceExchange{}, ErrGrantExpired
	}
	if err != nil || resp.StatusCode != 200 || pair.Error != "" || pair.AccessToken == "" {
		return DeviceExchange{}, errRefreshUnavailable
	}
	return pair, nil
}

func (g *ReadGrant) renew(ctx context.Context, client http.Client, now time.Time) error {
	pair, err := RefreshDevice(ctx, client, g.ClientID, g.Refresh)
	if err != nil {
		return err
	}
	if pair.RefreshToken == "" || pair.ExpiresIn <= 0 {
		return errRefreshUnavailable
	}
	g.Token, g.Refresh = pair.AccessToken, pair.RefreshToken
	g.Expires = now.Add(time.Duration(pair.ExpiresIn) * time.Second)
	g.RefreshExpires = time.Time{}
	if pair.RefreshExpiresIn > 0 {
		g.RefreshExpires = now.Add(time.Duration(pair.RefreshExpiresIn) * time.Second)
	}
	return nil
}
