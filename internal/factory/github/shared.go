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
	"strconv"
	"strings"
	"sync"
	"time"
)

const ViaSharedApp = "shared_app"
const RefreshBefore = 5 * time.Minute

// Only renewals wait for the exchange. Replacements and passive reads
// can run under the session lock and must never wait for GitHub.
var renewalMu sync.Mutex
var grantMu sync.Mutex

func (g ReadGrant) Identity() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(ViaSharedApp+"\x00"+g.ClientID+"\x00"+g.Login+"\x00"+g.SessionID)))
}

var ErrGrantExpired = errors.New("GitHub read access expired")
var ErrRefreshUnavailable = errors.New("GitHub renewal is temporarily unavailable")

var ErrGrantStorage = errors.New("could not save GitHub renewal")

type renewal struct {
	exchanging bool
	pending    *ReadGrant
	retry      time.Time
}

var renewals = make(map[string]renewal)

func unsavedGrant(g ReadGrant) error {
	if g.Expired {
		return errors.Join(ErrGrantExpired, ErrGrantStorage)
	}
	return ErrGrantStorage
}

// SavedGrant reads only durable state. A failed directory sync may have
// already made a replacement visible on disk.
func SavedGrant(path string) (ReadGrant, error) {
	grantMu.Lock()
	defer grantMu.Unlock()
	if renewals[path].pending != nil {
		return ReadGrant{}, unsavedGrant(*renewals[path].pending)
	}
	return LoadReadGrant(path)
}

// CurrentGrant is shared by the poller, setup and the originating session.
// A refused grant remains as a receipt so no broader credential takes over.
func CurrentGrant(ctx context.Context, path string, client http.Client, clock func() time.Time) (ReadGrant, error) {
	renewalMu.Lock()
	defer renewalMu.Unlock()
	grantMu.Lock()
	defer grantMu.Unlock()
	state := renewals[path]
	if state.pending != nil {
		if saveReadGrant(path, *state.pending) != nil {
			return ReadGrant{}, unsavedGrant(*renewals[path].pending)
		}
		delete(renewals, path)
	}
	now := clock()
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
		if now.Before(state.retry) {
			err = ErrRefreshUnavailable
		} else {
			renewals[path] = renewal{exchanging: true}
			grantMu.Unlock()
			err = g.renew(ctx, client, now)
			grantMu.Lock()
			// SaveReadGrant clears the entry when another sign-in or an
			// explicit grant replaces this reader during the exchange.
			if !renewals[path].exchanging {
				return LoadReadGrant(path)
			}
			delete(renewals, path)
			if err != nil && !errors.Is(err, ErrGrantExpired) {
				delay := 30 * time.Second
				var later retryAfter
				if errors.As(err, &later) {
					delay = min(5*time.Minute, max(delay, time.Duration(later)))
				}
				renewals[path] = renewal{retry: clock().Add(delay)}
			}
		}
	}
	if errors.Is(err, ErrGrantExpired) {
		g.Expired = true
		g.Token, g.Refresh = "", ""
	} else if err != nil {
		if clock().Before(g.Expires) {
			return g, nil
		}
		return ReadGrant{}, err
	}
	if saveErr := saveReadGrant(path, g); saveErr != nil {
		renewals[path] = renewal{pending: &g}
		return ReadGrant{}, unsavedGrant(*renewals[path].pending)
	}
	delete(renewals, path)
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

type retryAfter time.Duration

func (retryAfter) Error() string { return ErrRefreshUnavailable.Error() }
func (retryAfter) Unwrap() error { return ErrRefreshUnavailable }

// RefreshDevice exchanges a rotating device credential with the public
// client ID alone. GitHub's response body must never become an error.
func RefreshDevice(ctx context.Context, client http.Client, id, refresh string) (DeviceExchange, error) {
	form := url.Values{"client_id": {id}, "grant_type": {"refresh_token"}, "refresh_token": {refresh}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://github.com/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return DeviceExchange{}, ErrRefreshUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if client.Timeout == 0 {
		client.Timeout = deviceTimeout
	}
	resp, err := client.Do(req)
	if err != nil {
		return DeviceExchange{}, ErrRefreshUnavailable
	}
	defer resp.Body.Close()
	var pair DeviceExchange
	if resp.StatusCode >= 500 || resp.StatusCode == 429 || resp.StatusCode == 403 && (resp.Header.Get("Retry-After") != "" || resp.Header.Get("X-RateLimit-Remaining") == "0") {
		value := resp.Header.Get("Retry-After")
		if seconds, e := strconv.Atoi(value); e == nil && seconds > 0 {
			return DeviceExchange{}, retryAfter(time.Duration(min(seconds, 300)) * time.Second)
		}
		if date, e := http.ParseTime(value); e == nil {
			return DeviceExchange{}, retryAfter(time.Until(date))
		}
		if reset, e := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); e == nil {
			return DeviceExchange{}, retryAfter(time.Until(time.Unix(reset, 0)))
		}
		return DeviceExchange{}, ErrRefreshUnavailable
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
		return DeviceExchange{}, ErrRefreshUnavailable
	}
	return pair, nil
}

func (g *ReadGrant) renew(ctx context.Context, client http.Client, now time.Time) error {
	pair, err := RefreshDevice(ctx, client, g.ClientID, g.Refresh)
	if err != nil {
		return err
	}
	if pair.RefreshToken == "" || pair.ExpiresIn <= 0 {
		return ErrRefreshUnavailable
	}
	g.Token, g.Refresh = pair.AccessToken, pair.RefreshToken
	g.Expires = now.Add(time.Duration(pair.ExpiresIn) * time.Second)
	g.RefreshExpires = time.Time{}
	if pair.RefreshExpiresIn > 0 {
		g.RefreshExpires = now.Add(time.Duration(pair.RefreshExpiresIn) * time.Second)
	}
	return nil
}
