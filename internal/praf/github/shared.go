package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// UserInstallation is an installation visible to a GitHub App user.
type UserInstallation struct {
	SuspendedAt *time.Time `json:"suspended_at"`
	ID          int64      `json:"id"`
	Name        string     `json:"app_name"`
	Slug        string     `json:"app_slug"`
	Account     struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"account"`
	Selection string `json:"repository_selection"`
	URL       string `json:"html_url"`
}

// InstallationRepo retains setup's archive and checkout information too.
type InstallationRepo struct {
	FullName string    `json:"full_name"`
	Private  bool      `json:"private"`
	Pushed   time.Time `json:"pushed_at"`
	Open     int       `json:"open_issues_count"`
	Language string    `json:"language"`
	Archived bool      `json:"archived"`
	SizeKB   int       `json:"size"`
}

func (c *client) UserInstallations(ctx context.Context) ([]UserInstallation, error) {
	return installationPages[UserInstallation](ctx, c, "/user/installations", "installations", false)
}

func installationPages[T any](ctx context.Context, c *client, path, field string, firstOnly bool) ([]T, error) {
	var out []T
	for page := 1; page <= 100; page++ {
		u := fmt.Sprintf("%s%s?per_page=100&page=%d", c.baseURL, path, page)
		body, _, err := c.cachedRead(u, 0, func(tag string) ([]byte, string, error) { return c.readTagged(ctx, u, tag) })
		if err != nil {
			// Installation errors may be shown in setup. Never forward an upstream body.
			var api *APIError
			if errors.As(err, &api) {
				return nil, &APIError{StatusCode: api.StatusCode, RateLimited: api.RateLimited, RetryAfter: api.RetryAfter}
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("GitHub installations are unavailable")
		}
		var envelope map[string]json.RawMessage
		var rows []T
		if json.Unmarshal(body, &envelope) != nil || json.Unmarshal(envelope[field], &rows) != nil || rows == nil {
			return nil, errors.New("invalid GitHub installation response")
		}
		out = append(out, rows...)
		var total int
		_ = json.Unmarshal(envelope["total_count"], &total)
		if firstOnly || (total > 0 && len(out) >= total) || len(rows) == 0 || (total == 0 && len(rows) < 100) {
			return out, nil
		}
	}
	return nil, errors.New("GitHub installation list exceeds the discovery limit")
}

func (c *client) InstallationRepos(ctx context.Context) ([]InstallationRepo, error) {
	_, rows, err := c.discoverInstallations(ctx, false, true)
	return rows, err
}

// InstallationStatus checks repository access without walking every page.
func (c *client) InstallationStatus(ctx context.Context) ([]UserInstallation, error) {
	installs, _, err := c.discoverInstallations(ctx, true, true)
	return installs, err
}

type discoveryKey struct{}

// TrackDiscovery collects inaccessible accounts without turning a usable
// repository list into an error. Read the report after discovery returns.
func TrackDiscovery(ctx context.Context) (context.Context, *DiscoveryReport) {
	report := &DiscoveryReport{}
	return context.WithValue(ctx, discoveryKey{}, report), report
}

type DiscoveryReport struct {
	FailedAccounts []string
}

var ErrNoReadableInstallation = errors.New("GitHub could not read repositories from any installation")

func (c *client) discoverInstallations(ctx context.Context, statusOnly, recheck bool) ([]UserInstallation, []InstallationRepo, error) {
	installs, err := c.UserInstallations(ctx)
	if err != nil {
		return nil, nil, err
	}
	var out []InstallationRepo
	var failed []string
	readable := false
	for _, install := range installs {
		if install.SuspendedAt != nil {
			continue
		}
		rows, err := installationPages[InstallationRepo](ctx, c, fmt.Sprintf("/user/installations/%d/repositories", install.ID), "repositories", statusOnly)
		if err != nil {
			var status *APIError
			// Cancellation, authentication and rate limits affect the entire
			// walk. Other failures can be confined to one account.
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			if errors.As(err, &status) && (status.RateLimited || status.StatusCode == 401 || status.StatusCode == 429) {
				return installs, nil, err
			}
			// Membership can change during the walk. Rebuild once before
			// treating the remaining inaccessible installations as unavailable.
			if recheck && status != nil && (status.StatusCode == 403 || status.StatusCode == 404) {
				return c.discoverInstallations(ctx, statusOnly, false)
			}
			account := install.Account.Login
			if account == "" {
				account = fmt.Sprintf("installation %d", install.ID)
			}
			failed = append(failed, account)
			continue
		}
		// Even an empty selection proves the installation was readable.
		readable = true
		if statusOnly {
			break
		}
		out = append(out, rows...)
	}
	if len(installs) > 0 && !readable {
		return installs, nil, ErrNoReadableInstallation
	}
	if report, _ := ctx.Value(discoveryKey{}).(*DiscoveryReport); report != nil && !statusOnly {
		report.FailedAccounts = failed
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FullName < out[j].FullName })
	return installs, out, nil
}

// SharedRepos scopes conditional reads to one verified sign-in across rotations.
func (c *client) SharedRepos(ctx context.Context, identity string) ([]RepoInfo, error) {
	scoped := *c
	scoped.cacheIdentity = identity
	rows, err := scoped.InstallationRepos(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RepoInfo, 0, len(rows))
	for _, row := range rows {
		owner, name, _ := strings.Cut(row.FullName, "/")
		out = append(out, RepoInfo{Full: row.FullName, Owner: owner, Name: name, Private: row.Private, Pushed: row.Pushed, Open: row.Open, Language: row.Language})
	}
	scoped.fillOpenIssues(ctx, out)
	return out, nil
}
