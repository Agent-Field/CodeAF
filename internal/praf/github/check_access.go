package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const checkPermissionFresh = time.Hour

// CheckAccessError accompanies whatever results the other readable API returned.
// A partial read must not authorize readiness or merge as if CI were complete.
type CheckAccessError struct {
	RunsDenied     bool
	StatusesDenied bool
	Repository     string
}

func (e *CheckAccessError) Error() string {
	permission := "Checks: read"
	if e.StatusesDenied {
		permission = "Commit statuses: read"
	}
	if e.RunsDenied && e.StatusesDenied {
		permission = "Checks: read and Commit statuses: read"
	}
	return fmt.Sprintf("This GitHub token can't read check results for %s. Give it the %s permission or use a GitHub App with that permission.", e.Repository, permission)
}

type checkAccessRow struct {
	mu          sync.Mutex
	deniedUntil time.Time
	denied      error
}

type checkRateRow struct {
	until time.Time
	err   APIError
}

// Capability refusals are shared across clients and heads, scoped to the API
// host, repository and credential hash. The separate token-wide pause prevents
// every following job from spending another request on an exhausted budget.
var checkReads = struct {
	sync.Mutex
	access map[readKey]*checkAccessRow
	rates  map[readKey]checkRateRow
}{access: map[readKey]*checkAccessRow{}, rates: map[readKey]checkRateRow{}}

type checkPolling struct{}

func (c *client) checkRateLimit() error {
	checkReads.Lock()
	defer checkReads.Unlock()
	key := keyOf(c.token, c.baseURL)
	row, ok := checkReads.rates[key]
	if !ok {
		return nil
	}
	remaining := row.until.Sub(readCacheNow())
	if remaining <= 0 {
		delete(checkReads.rates, key)
		return nil
	}
	e := row.err
	e.RetryAfter = remaining
	return &e
}

func (c *client) noteCheckRate(err error) {
	var ae *APIError
	if !errors.As(err, &ae) || !ae.IsRateLimited() {
		return
	}
	pause := ae.RetryAfter
	if pause <= 0 {
		pause = time.Minute
	}
	checkReads.Lock()
	defer checkReads.Unlock()
	if len(checkReads.rates) >= readCacheRows {
		clear(checkReads.rates)
	}
	key := keyOf(c.token, c.baseURL)
	until := readCacheNow().Add(pause)
	if until.After(checkReads.rates[key].until) {
		checkReads.rates[key] = checkRateRow{until: until, err: *ae}
	}
}

func checkPermissionDenied(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.StatusCode == http.StatusForbidden && !ae.IsRateLimited()
}

func (c *client) readChecks(ctx context.Context, owner, repo, area, rawurl string) ([]byte, string, error) {
	key := keyOf(c.token, c.repoURL(strings.ToLower(owner), strings.ToLower(repo), "/#"+area))
	checkReads.Lock()
	row := checkReads.access[key]
	if row == nil {
		if len(checkReads.access) >= readCacheRows {
			clear(checkReads.access)
		}
		row = &checkAccessRow{}
		checkReads.access[key] = row
	}
	checkReads.Unlock()
	// Serialize first probes so simultaneous jobs learn one refusal together.
	row.mu.Lock()
	defer row.mu.Unlock()
	if err := c.checkRateLimit(); err != nil {
		return nil, "", err
	}
	if readCacheNow().Before(row.deniedUntil) {
		return nil, "", row.denied
	}
	body, tag, err := c.read(context.WithValue(ctx, checkPolling{}, true), rawurl, "")
	if checkPermissionDenied(err) {
		row.denied, row.deniedUntil = err, readCacheNow().Add(checkPermissionFresh)
	}
	return body, tag, err
}
