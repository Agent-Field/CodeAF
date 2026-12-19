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

// checkPermissionFresh is how long a permission refusal is shared: long enough
// that every job following a pull request stops spending calls on it, short
// enough that a token its person fixes is read again within minutes.
const checkPermissionFresh = 5 * time.Minute

// CheckAccessError accompanies whatever results the other readable API returned.
// A partial read must not authorize readiness or merge as if CI were complete.
// The text names only what each refusal can be fixed with: GitHub offers
// fine-grained personal access tokens no Checks permission, so the check-run
// refusal never asks for that permission and points at the ways around it.
type CheckAccessError struct {
	RunsDenied     bool
	StatusesDenied bool
	Repository     string
}

func (e *CheckAccessError) Error() string {
	fix := " GitHub offers fine-grained personal access tokens no Checks permission, so read check runs with the job's person signed in to GitHub again, a GitHub App with Checks: read, or a classic token with the repo scope."
	switch {
	case e.RunsDenied && e.StatusesDenied:
		fix = " Give it the Commit statuses: read permission." + fix
	case e.StatusesDenied:
		fix = " Give it the Commit statuses: read permission or use a GitHub App with that permission."
	}
	return fmt.Sprintf("This GitHub token can't read check results for %s.%s", e.Repository, fix)
}

type checkAccessRow struct {
	mu          sync.Mutex
	deniedUntil time.Time
	denied      error
	// readable is set once this API answered; later reads skip the row's lock.
	readable bool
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

// checkPermissionDenied says err is GitHub refusing the token this read. An
// organization's SAML enforcement is not a missing permission (the token needs
// authorizing for the organization, not another scope), so it is not shared.
func checkPermissionDenied(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.StatusCode == http.StatusForbidden && !ae.IsRateLimited() &&
		!strings.Contains(strings.ToLower(ae.Body), "saml")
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
	if err := c.checkRateLimit(); err != nil {
		return nil, "", err
	}
	row.mu.Lock()
	if readCacheNow().Before(row.deniedUntil) {
		denied := row.denied
		row.mu.Unlock()
		return nil, "", denied
	}
	if row.readable {
		// Known readable: jobs reading the same checks do not wait on one
		// another's requests.
		row.mu.Unlock()
		body, tag, err := c.read(context.WithValue(ctx, checkPolling{}, true), rawurl, "")
		if checkPermissionDenied(err) {
			row.mu.Lock()
			row.denied, row.deniedUntil, row.readable = err, readCacheNow().Add(checkPermissionFresh), false
			row.mu.Unlock()
		}
		return body, tag, err
	}
	// A first probe, or the first after a refusal lapsed: one job asks and the
	// others wait for its answer, so simultaneous jobs learn one refusal together.
	defer row.mu.Unlock()
	body, tag, err := c.read(context.WithValue(ctx, checkPolling{}, true), rawurl, "")
	switch {
	case checkPermissionDenied(err):
		row.denied, row.deniedUntil = err, readCacheNow().Add(checkPermissionFresh)
	case err == nil:
		row.readable = true
	}
	return body, tag, err
}
