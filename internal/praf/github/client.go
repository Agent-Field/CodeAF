// Package github is a small REST client for the GitHub API used by the PR-AF
// review pipeline: fetch a PR (metadata + changed files + commits + unified
// diff), and post a review with inline comments.
//
// It is a faithful port of src/pr_af/github/client.py. Behavioural contract
// (byte-exact with Python):
//   - ParsePRURL: regexp ^https?://github\.com/([^/]+)/([^/]+)/pull/(\d+).
//   - FetchPR: 4 attempts, sleep 2.0*(attempt+1)s between them, retry on
//     transport errors + 5xx + 403/429, fail fast on any other 4xx.
//   - Per-request timeouts: 30s (fetch), 60s (post).
//   - Redirects followed (Go's default http.Client) — matches httpx
//     follow_redirects=True on the fetch client (see divergence notes below).
//   - Pagination of /files and /commits at per_page=100.
//   - Diff via Accept: application/vnd.github.v3.diff.
//   - Auth: the token the constructor is handed, or none. (pr-af's served
//     node also signed in as a GitHub App; codeaf carries no App key.)
//   - PostReview surfaces HTTP failures (incl. 422 "own pull request") as a
//     typed *APIError carrying StatusCode + Body so the orchestrator can
//     detect the 422 and downgrade the event to COMMENT.
//
// Divergences from Python (intentional, behaviourally inert in production):
//   - Go's http.Client follows redirects for every request; Python leaves
//     follow_redirects at its default (off) for the post-review call and only
//     enables it for fetch. That endpoint never redirects on api.github.com,
//     so this is inert.
//   - Debug print() lines from the Python client are dropped (they are stdout
//     diagnostics, not behaviour).
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/githubcalls"
	"github.com/Agent-Field/codeaf/internal/praf/schemas"
)

const defaultBaseURL = "https://api.github.com"

const postReviewMaxAttempts = 3

var prURLRe = regexp.MustCompile(`^https?://github\.com/([^/]+)/([^/]+)/pull/(\d+)`)

// APIError is returned for any GitHub response with status >= 400. It carries
// the status code and raw response body so callers can classify failures — in
// particular the orchestrator inspects StatusCode==422 with Body containing
// "own pull request" to downgrade the review event to COMMENT and retry.
type APIError struct {
	StatusCode int
	Body       string
	URL        string
	// RetryAfter is how long GitHub asked to be left alone, read off
	// Retry-After or, for a spent rate limit, X-RateLimit-Reset; zero when it
	// said nothing. Check polling schedules its next read after this pause.
	RetryAfter time.Duration
	// RateLimited preserves quota headers even when no future reset was supplied.
	RateLimited bool
}

// IsRateLimited distinguishes a temporary quota refusal from missing access.
func (e *APIError) IsRateLimited() bool {
	return e.StatusCode == 429 || (e.StatusCode == 403 && (e.RateLimited || e.RetryAfter > 0 || strings.Contains(strings.ToLower(e.Body), "rate limit")))
}

func (e *APIError) Error() string {
	return fmt.Sprintf("github api error: status=%d url=%s body=%s", e.StatusCode, e.URL, e.Body)
}

// transportError wraps a connection/read/timeout failure (anything returned by
// http.Client.Do or reading the response body). It mirrors httpx.TransportError
// so the FetchPR retry loop can distinguish retryable transport failures from
// non-retryable local errors (e.g. JSON decode), which Python does not catch.
type transportError struct{ err error }

func (e *transportError) Error() string { return e.err.Error() }
func (e *transportError) Unwrap() error { return e.err }

// Client is the GitHub surface the review pipeline depends on.
type Client interface {
	ParsePRURL(url string) (owner, repo string, number int, err error)
	FetchPR(ctx context.Context, owner, repo string, number int) (schemas.GitHubPRData, error)
	PostReview(ctx context.Context, owner, repo string, number int, review schemas.GitHubReview, commitID string) (map[string]any, error)
}

// WithTokenSource resolves access again for each request in a long poll.
func (c *client) WithTokenSource(source func(context.Context) string) *client {
	c.source = source
	return c
}

type client struct {
	source        func(context.Context) string
	cacheIdentity string
	token         string

	baseURL    string
	httpClient *http.Client

	// sleepFn overrides the inter-attempt backoff sleep (tests set a no-op).
	// nil => real ctx-aware sleep.
	sleepFn func(ctx context.Context, d time.Duration) error
}

var _ Client = (*client)(nil)

// NewClient builds a GitHub client on token, which may be empty for a public
// repository. The caller resolves it (internal/praf's githubToken: GH_TOKEN,
// GITHUB_TOKEN, then `gh auth token`); pr-af's served node also signed in as
// a GitHub App, which codeaf does not carry.
// NewClientAt is a client of the GitHub API at base in place of
// https://api.github.com: an organization server's job GitHub API door, for
// one.
func NewClientAt(token, base string) *client {
	c := NewClient(token)
	c.baseURL = strings.TrimRight(base, "/")
	return c
}

func NewClient(token string) *client {
	return &client{
		token:      token,
		baseURL:    defaultBaseURL,
		httpClient: &http.Client{Transport: githubcalls.Transport(nil)},
	}
}

// ParsePRURL extracts owner, repo and PR number from a GitHub PR URL.
func (c *client) ParsePRURL(url string) (owner, repo string, number int, err error) {
	m := prURLRe.FindStringSubmatch(url)
	if m == nil {
		return "", "", 0, fmt.Errorf("Invalid GitHub PR URL: %s", url)
	}
	n, convErr := strconv.Atoi(m[3])
	if convErr != nil {
		return "", "", 0, fmt.Errorf("Invalid GitHub PR URL: %s", url)
	}
	return m[1], m[2], n, nil
}

// sleep waits d, honouring ctx cancellation. Overridable via sleepFn for tests.
func (c *client) sleep(ctx context.Context, d time.Duration) error {
	if c.sleepFn != nil {
		return c.sleepFn(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// request performs a single HTTP request with a per-call timeout, returning the
// response body. On status >= 400 it returns (*APIError). On a transport/read
// failure it returns (*transportError). jsonBody, when non-nil, is JSON-encoded
// as the request body with Content-Type: application/json.
func (c *client) request(ctx context.Context, method, rawurl string, headers map[string]string, jsonBody any, timeout time.Duration) ([]byte, error) {
	data, _, err := c.requestTagged(ctx, method, rawurl, headers, jsonBody, timeout, "")
	return data, err
}

// requestTagged is [client.request] with a conditional read: etag, when it is
// not empty, is sent as If-None-Match, and a 304 answers [ErrNotModified] with
// no body. The response's own ETag comes back beside the body so the caller
// can ask the same question next time for nothing: GITHUB DOES NOT COUNT A 304
// AGAINST THE RATE LIMIT, which is what lets a poll of an unchanged list run
// every minute all day.
func (c *client) requestTagged(ctx context.Context, method, rawurl string, headers map[string]string, jsonBody any, timeout time.Duration, etag string) ([]byte, string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var body io.Reader
	if jsonBody != nil {
		b, err := json.Marshal(jsonBody)
		if err != nil {
			return nil, "", err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, rawurl, body)
	if err != nil {
		return nil, "", err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if c.source != nil {
		token := c.source(reqCtx)
		if token == "" {
			return nil, "", errors.New("GitHub access unavailable")
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if jsonBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	hc := c.httpClient
	if ctx.Value(noIssueRedirect{}) != nil {
		copy := *hc
		copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		hc = &copy
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, "", &transportError{err: err}
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, "", &transportError{err: readErr}
	}
	if ctx.Value(noIssueRedirect{}) != nil && resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, "", errIssueRedirect
	}
	if resp.StatusCode == http.StatusNotModified {
		return nil, etag, ErrNotModified
	}
	if resp.StatusCode >= 400 {
		e := &APIError{StatusCode: resp.StatusCode, Body: string(data), URL: rawurl, RetryAfter: retryAfter(resp.Header, readCacheNow())}
		e.RateLimited = resp.StatusCode == 429 || (resp.StatusCode == 403 && (resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" || strings.Contains(strings.ToLower(e.Body), "rate limit")))
		// Check polling schedules its next read from this pause; every other
		// read keeps its own short retries when GitHub named no reset.
		if e.RateLimited && e.RetryAfter <= 0 && ctx.Value(checkPolling{}) != nil {
			// A primary rate-limit body can name a reset without Remaining.
			// Secondary limits use Retry-After or a conservative minute.
			if !strings.Contains(strings.ToLower(e.Body), "secondary") {
				if n, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
					e.RetryAfter = max(0, time.Unix(n, 0).Sub(readCacheNow()))
				}
			}
			if e.RetryAfter <= 0 {
				e.RetryAfter = time.Minute
			}
		}
		return data, "", e
	}
	if ctx.Value(checkPolling{}) != nil && strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) == "0" {
		// A successful read can spend the last call. Keep its answer, and
		// pause the next endpoint or job before it meets a predictable 403.
		c.noteCheckRate(&APIError{StatusCode: http.StatusForbidden, RateLimited: true, URL: rawurl, RetryAfter: retryAfter(resp.Header, readCacheNow())})
	}
	return data, resp.Header.Get("ETag"), nil
}

// headersForRepo builds request headers: the token when there is one, and
// none for a public repository read without one.
func (c *client) headersForRepo(_ context.Context, _, _ string) (map[string]string, error) {
	headers := map[string]string{"Accept": "application/vnd.github+json"}
	if c.token != "" {
		headers["Authorization"] = "Bearer " + c.token
	}
	return headers, nil
}

// FetchPR fetches PR metadata, changed files, commit messages and the unified
// diff, retrying transient failures.
func (c *client) FetchPR(ctx context.Context, owner, repo string, number int) (schemas.GitHubPRData, error) {
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		data, err := c.fetchPROnce(ctx, owner, repo, number)
		if err == nil {
			return data, nil
		}

		var apiErr *APIError
		if errors.As(err, &apiErr) {
			s := apiErr.StatusCode
			if s >= 400 && s < 500 && s != 403 && s != 429 {
				return schemas.GitHubPRData{}, err // fail fast on other 4xx
			}
			// 5xx / 403 / 429 => retryable
		} else {
			var te *transportError
			if !errors.As(err, &te) {
				// Not an HTTP status error and not a transport error (e.g. a
				// JSON decode error). Python never catches these, so propagate
				// immediately rather than retrying.
				return schemas.GitHubPRData{}, err
			}
			// transport => retryable
		}

		lastErr = err
		if serr := c.sleep(ctx, time.Duration(2*(attempt+1))*time.Second); serr != nil {
			return schemas.GitHubPRData{}, serr
		}
	}
	return schemas.GitHubPRData{}, lastErr
}

// prMetadataResp mirrors the fields read from the PR-metadata JSON.
type prMetadataResp struct {
	Title  string  `json:"title"`
	Body   *string `json:"body"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
	Base struct {
		SHA string `json:"sha"`
	} `json:"base"`
	Head struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

type fileResp struct {
	Filename         string  `json:"filename"`
	Status           *string `json:"status"` // pointer: absent => default "modified"
	Additions        int     `json:"additions"`
	Deletions        int     `json:"deletions"`
	Patch            string  `json:"patch"`
	PreviousFilename *string `json:"previous_filename"`
}

type commitResp struct {
	Commit struct {
		Message string `json:"message"`
	} `json:"commit"`
}

func (c *client) fetchPROnce(ctx context.Context, owner, repo string, number int) (schemas.GitHubPRData, error) {
	authHeaders, err := c.headersForRepo(ctx, owner, repo)
	if err != nil {
		return schemas.GitHubPRData{}, err
	}

	// 1. PR metadata.
	metaBody, err := c.request(ctx, http.MethodGet,
		fmt.Sprintf("%s/repos/%s/%s/pulls/%d", c.baseURL, owner, repo, number),
		authHeaders, nil, 30*time.Second)
	if err != nil {
		return schemas.GitHubPRData{}, err
	}
	var meta prMetadataResp
	if err := json.Unmarshal(metaBody, &meta); err != nil {
		return schemas.GitHubPRData{}, err
	}

	// 2. Changed files (paginated at per_page=100).
	changedFiles := []schemas.ChangedFile{}
	for page := 1; ; page++ {
		filesBody, err := c.request(ctx, http.MethodGet,
			fmt.Sprintf("%s/repos/%s/%s/pulls/%d/files?per_page=100&page=%d", c.baseURL, owner, repo, number, page),
			authHeaders, nil, 30*time.Second)
		if err != nil {
			return schemas.GitHubPRData{}, err
		}
		var filesPage []fileResp
		if err := json.Unmarshal(filesBody, &filesPage); err != nil {
			return schemas.GitHubPRData{}, err
		}
		if len(filesPage) == 0 {
			break
		}
		for _, f := range filesPage {
			status := "modified"
			if f.Status != nil {
				status = *f.Status
			}
			changedFiles = append(changedFiles, schemas.ChangedFile{
				Path:         f.Filename,
				Status:       status,
				Additions:    f.Additions,
				Deletions:    f.Deletions,
				Patch:        f.Patch,
				PreviousPath: f.PreviousFilename,
			})
		}
		if len(filesPage) < 100 {
			break
		}
	}

	// 3. Commit messages (paginated at per_page=100).
	commitMessages := []string{}
	for page := 1; ; page++ {
		commitsBody, err := c.request(ctx, http.MethodGet,
			fmt.Sprintf("%s/repos/%s/%s/pulls/%d/commits?per_page=100&page=%d", c.baseURL, owner, repo, number, page),
			authHeaders, nil, 30*time.Second)
		if err != nil {
			return schemas.GitHubPRData{}, err
		}
		var commitsData []commitResp
		if err := json.Unmarshal(commitsBody, &commitsData); err != nil {
			return schemas.GitHubPRData{}, err
		}
		if len(commitsData) == 0 {
			break
		}
		for _, cm := range commitsData {
			if cm.Commit.Message != "" {
				commitMessages = append(commitMessages, cm.Commit.Message)
			}
		}
		if len(commitsData) < 100 {
			break
		}
	}

	// 4. Unified diff (same endpoint, diff Accept header).
	diffHeaders := make(map[string]string, len(authHeaders))
	for k, v := range authHeaders {
		diffHeaders[k] = v
	}
	diffHeaders["Accept"] = "application/vnd.github.v3.diff"
	diffBody, err := c.request(ctx, http.MethodGet,
		fmt.Sprintf("%s/repos/%s/%s/pulls/%d", c.baseURL, owner, repo, number),
		diffHeaders, nil, 30*time.Second)
	if err != nil {
		return schemas.GitHubPRData{}, err
	}

	labels := []string{}
	for _, l := range meta.Labels {
		if l.Name != "" {
			labels = append(labels, l.Name)
		}
	}
	description := ""
	if meta.Body != nil {
		description = *meta.Body
	}

	return schemas.GitHubPRData{
		Owner:          owner,
		Repo:           repo,
		Number:         number,
		Title:          meta.Title,
		Description:    description,
		Labels:         labels,
		Author:         meta.User.Login,
		BaseSHA:        meta.Base.SHA,
		HeadSHA:        meta.Head.SHA,
		CommitMessages: commitMessages,
		Diff:           string(diffBody),
		ChangedFiles:   changedFiles,
	}, nil
}

// PostReview posts a review with inline comments to a PR. Comments are included
// only when their original list is non-empty, filtered to those with a path and
// a positive line. On any HTTP failure (including the 422 "own pull request"
// case the orchestrator downgrades) it returns a typed *APIError.
func (c *client) PostReview(ctx context.Context, owner, repo string, number int, review schemas.GitHubReview, commitID string) (map[string]any, error) {
	payload := map[string]any{
		"body":  review.Body,
		"event": review.Event,
	}
	if commitID != "" {
		payload["commit_id"] = commitID
	}
	if len(review.Comments) > 0 {
		comments := make([]map[string]any, 0, len(review.Comments))
		for _, cm := range review.Comments {
			if cm.Path != "" && cm.Line > 0 {
				comments = append(comments, map[string]any{
					"path": cm.Path,
					"line": cm.Line,
					"side": cm.Side,
					"body": cm.Body,
				})
			}
		}
		payload["comments"] = comments
	}

	authHeaders, err := c.headersForRepo(ctx, owner, repo)
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/pulls/%d/reviews", c.baseURL, owner, repo, number)

	var lastErr error
	for attempt := 0; attempt < postReviewMaxAttempts; attempt++ {
		body, err := c.request(ctx, http.MethodPost, endpoint, authHeaders, payload, 60*time.Second)
		if err == nil {
			var result map[string]any
			if err := json.Unmarshal(body, &result); err != nil {
				return nil, err
			}
			return result, nil
		}
		if !isRetryablePostReviewError(err) {
			return nil, err
		}

		lastErr = err
		if attempt == postReviewMaxAttempts-1 {
			break
		}
		if err := c.sleep(ctx, time.Duration(1<<(attempt+1))*time.Second); err != nil {
			return nil, err
		}
	}
	return nil, lastErr
}

// isRetryablePostReviewError reports whether a review creation failure is
// transient. Client errors are deliberately excluded so the orchestrator can
// retain ownership of its semantic 422 own-PR fallback.
func isRetryablePostReviewError(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode >= 500 && apiErr.StatusCode <= 599
	}
	var transportErr *transportError
	return errors.As(err, &transportErr)
}

// OpenPullRequest answers the number of the open pull request into owner/repo
// whose head is head (`owner:branch`), or 0 when there is none. codeaf asks it
// for a bare `/review`, which reviews the current branch's pull request.
func (c *client) OpenPullRequest(ctx context.Context, owner, repo, head string) (int, error) {
	headers, err := c.headersForRepo(ctx, owner, repo)
	if err != nil {
		return 0, err
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/pulls?state=open&per_page=1&head=%s", c.baseURL, owner, repo, url.QueryEscape(head))
	body, err := c.request(ctx, http.MethodGet, endpoint, headers, nil, 30*time.Second)
	if err != nil {
		return 0, err
	}
	var pulls []struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(body, &pulls); err != nil {
		return 0, err
	}
	if len(pulls) == 0 {
		return 0, nil
	}
	return pulls[0].Number, nil
}
