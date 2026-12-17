package reporead

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/githubcalls"
)

const (
	githubDefaultBase  = "https://api.github.com"
	githubAPIVersion   = "2022-11-28"
	githubTreeMaxBytes = 8 << 20 // cap on /git/trees JSON body
	githubReadMaxBytes = 2 << 20 // max raw blob size fetched for op=read
	githubBlobBodyMax  = 3 << 20 // cap on base64 JSON envelope for one blob
	githubBlobCacheMax = 4 << 20 // per-reader cached blob bytes
	githubGrepMaxFiles = 30      // max blobs fetched by one remote grep
	githubGrepBudget   = 4 << 20 // max total bytes scanned by one remote grep
)

// GitHubOptions configures bounded, read-only looks straight against GitHub's
// REST API when the server keeps no local git checkout of a repository.
type GitHubOptions struct {
	Token   string       // caller's own GitHub access; empty is refused
	BaseURL string       // overrides https://api.github.com in tests
	Client  *http.Client // overrides transport; redirects are always disabled
}

type ghTree struct {
	entries   []entry
	byPath    map[string]entry
	truncated bool
}

// GitHubReader performs bounded, read-only looks against one repository on
// GitHub using the caller's own GitHub access. It caches the default commit,
// tree, and bounded blobs for one Look closer run and is never shared across callers.
type GitHubReader struct {
	owner, name, repo, token, baseURL string
	client                            *http.Client

	mu                   sync.Mutex
	defBranch, defCommit string
	trees                map[string]*ghTree
	blobs                map[string][]byte
	blobBytes            int64
}

// NewGitHubReader opens a GitHub-backed reader for repo ("owner/name").
func NewGitHubReader(repo string, opts GitHubOptions) (*GitHubReader, error) {
	owner, name, ok := strings.Cut(strings.TrimSpace(repo), "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return nil, BadInput("repo must be owner/name")
	}
	token := strings.TrimSpace(opts.Token)
	if token == "" {
		return nil, factory.NeedsGitHubAccess{Repo: owner + "/" + name}
	}
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = githubDefaultBase
	}
	client := http.Client{Timeout: opTime}
	if opts.Client != nil {
		client = *opts.Client
		if client.Timeout == 0 {
			client.Timeout = opTime
		}
	} else {
		client.Transport = githubcalls.Transport(nil)
	}
	// Never follow redirects so the caller's token cannot be replayed elsewhere.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &GitHubReader{
		owner: owner, name: name, repo: owner + "/" + name, token: token, baseURL: base, client: &client,
		trees: map[string]*ghTree{}, blobs: map[string][]byte{},
	}, nil
}

// Head resolves the repository's default branch tip commit on GitHub.
func (g *GitHubReader) Head(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, opTime)
	defer cancel()
	_, commit, err := g.defaultCommit(ctx)
	return commit, err
}

// Read answers one bounded, read-only look against GitHub at the default
// branch or a job's 40-character head commit.
func (g *GitHubReader) Read(ctx context.Context, req Request) (api.RepoRead, error) {
	out, re, err := validateRequest(req)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, opTime)
	defer cancel()
	if req.Head != "" {
		out.At, out.Commit = "job", req.Head
	} else if out.Ref, out.Commit, err = g.defaultCommit(ctx); err != nil {
		return out, err
	}
	tr, err := g.loadTree(ctx, out.Commit, req.Head != "")
	if err != nil {
		return out, err
	}
	switch req.Op {
	case OpTree:
		err = g.tree(ctx, tr, &out)
	case OpGrep:
		err = g.grep(ctx, tr, re, req.Head == "", &out)
	default:
		err = g.readFile(ctx, tr, req, &out)
	}
	return out, err
}

func (g *GitHubReader) repoURL(rest string) string {
	return g.baseURL + "/repos/" + url.PathEscape(g.owner) + "/" + url.PathEscape(g.name) + rest
}

type ghStatusError struct{ status int }

func (e *ghStatusError) Error() string { return fmt.Sprintf("GitHub returned HTTP %d", e.status) }

func ghStatus(err error) int {
	var st *ghStatusError
	if errors.As(err, &st) {
		return st.status
	}
	return 0
}

func (g *GitHubReader) get(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	req.Header.Set("User-Agent", "codeaf-factory")
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return nil, &ghStatusError{status: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, BadInput("GitHub response exceeds remote read limit")
	}
	return body, nil
}

func classifyRepoError(err error) error {
	switch ghStatus(err) {
	case http.StatusUnauthorized:
		return errors.New("GitHub rejected your sign-in (HTTP 401)")
	case http.StatusForbidden:
		return errors.New("GitHub refused access to this repository (HTTP 403)")
	case http.StatusNotFound:
		return errors.New("GitHub can't show this repository with your GitHub sign-in")
	default:
		return err
	}
}

func (g *GitHubReader) defaultCommit(ctx context.Context) (string, string, error) {
	g.mu.Lock()
	branch, commit := g.defBranch, g.defCommit
	g.mu.Unlock()
	if branch != "" && commit != "" {
		return branch, commit, nil
	}
	raw, err := g.get(ctx, g.repoURL(""), 256<<10)
	if err != nil {
		return "", "", classifyRepoError(err)
	}
	var meta struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return "", "", err
	}
	if meta.DefaultBranch == "" {
		return "", "", NotFound("repository has no default branch")
	}
	refRaw, err := g.get(ctx, g.repoURL("/git/ref/heads/"+escapeSegments(meta.DefaultBranch)), 64<<10)
	if err != nil {
		if s := ghStatus(err); s == http.StatusNotFound || s == http.StatusConflict {
			return "", "", NotFound("default branch has no commits")
		}
		return "", "", classifyRepoError(err)
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := json.Unmarshal(refRaw, &ref); err != nil {
		return "", "", err
	}
	if !head40.MatchString(ref.Object.SHA) {
		return "", "", errors.New("GitHub returned an invalid commit SHA")
	}
	g.mu.Lock()
	g.defBranch, g.defCommit = meta.DefaultBranch, ref.Object.SHA
	g.mu.Unlock()
	return meta.DefaultBranch, ref.Object.SHA, nil
}

func (g *GitHubReader) loadTree(ctx context.Context, commit string, isJobHead bool) (*ghTree, error) {
	g.mu.Lock()
	cached := g.trees[commit]
	g.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	raw, err := g.get(ctx, g.repoURL("/git/trees/"+url.PathEscape(commit)+"?recursive=1"), githubTreeMaxBytes)
	if err != nil {
		if s := ghStatus(err); isJobHead && (s == http.StatusNotFound || s == http.StatusUnprocessableEntity) {
			return nil, NotFound("the job's head commit is not in this repository")
		}
		return nil, classifyRepoError(err)
	}
	var resp struct {
		Truncated bool `json:"truncated"`
		Tree      []struct {
			Path, Mode, Type, SHA string
			Size                  int64
		} `json:"tree"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	tr := &ghTree{entries: make([]entry, 0, len(resp.Tree)), byPath: make(map[string]entry, len(resp.Tree)), truncated: resp.Truncated}
	for _, t := range resp.Tree {
		e := entry{mode: t.Mode, kind: t.Type, object: t.SHA, size: t.Size, path: t.Path}
		tr.entries = append(tr.entries, e)
		tr.byPath[e.path] = e
	}
	g.mu.Lock()
	g.trees[commit] = tr
	g.mu.Unlock()
	return tr, nil
}

func (g *GitHubReader) tree(ctx context.Context, tr *ghTree, out *api.RepoRead) error {
	var children []entry
	if tr.truncated {
		var err error
		if children, _, err = g.contents(ctx, out.Commit, out.Path); err != nil {
			return err
		}
	} else {
		prefix := ""
		if out.Path != "" {
			prefix = out.Path + "/"
		}
		for _, e := range tr.entries {
			if prefix != "" && !strings.HasPrefix(e.path, prefix) {
				continue
			}
			if rel := strings.TrimPrefix(e.path, prefix); rel != "" && !strings.Contains(rel, "/") {
				children = append(children, e)
			}
		}
	}
	if len(children) == 0 && out.Path != "" {
		return NotFound("no such folder at this commit")
	}
	out.Entries = []api.RepoEntry{}
	for _, e := range children {
		if Denied(e.path) {
			continue
		}
		if len(out.Entries) == MaxEntries {
			out.Truncated = true
			break
		}
		row := api.RepoEntry{Path: e.path, Type: e.wireType()}
		if row.Type == "file" {
			row.Size = e.size
		}
		out.Entries = append(out.Entries, row)
	}
	return nil
}

// contents falls back to GitHub's non-recursive /contents endpoint when the
// recursive tree was truncated by GitHub.
func (g *GitHubReader) contents(ctx context.Context, commit, p string) (children []entry, one *entry, err error) {
	endpoint := g.repoURL("/contents")
	if p != "" {
		endpoint += "/" + escapeSegments(p)
	}
	raw, err := g.get(ctx, endpoint+"?ref="+url.QueryEscape(commit), 2<<20)
	if err != nil {
		if ghStatus(err) == http.StatusNotFound {
			return nil, nil, NotFound("no such path at this commit")
		}
		return nil, nil, classifyRepoError(err)
	}
	type item struct {
		Path, Type, SHA string
		Size            int64
	}
	toEntry := func(it item) entry {
		switch it.Type {
		case "dir":
			return entry{mode: "040000", kind: "tree", object: it.SHA, path: it.Path}
		case "symlink":
			return entry{mode: "120000", kind: "blob", object: it.SHA, path: it.Path}
		case "submodule":
			return entry{mode: "160000", kind: "commit", object: it.SHA, path: it.Path}
		default:
			return entry{mode: "100644", kind: "blob", object: it.SHA, size: it.Size, path: it.Path}
		}
	}
	if len(raw) > 0 && raw[0] == '[' {
		var rows []item
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			children = append(children, toEntry(r))
		}
		return children, nil, nil
	}
	var single item
	if err := json.Unmarshal(raw, &single); err != nil {
		return nil, nil, err
	}
	e := toEntry(single)
	return nil, &e, nil
}

func (g *GitHubReader) readFile(ctx context.Context, tr *ghTree, req Request, out *api.RepoRead) error {
	file, ok := tr.byPath[out.Path]
	if !ok && tr.truncated {
		children, one, err := g.contents(ctx, out.Commit, out.Path)
		switch {
		case errors.As(err, new(NotFound)):
		case err != nil:
			return err
		case one != nil:
			file, ok = *one, true
		case len(children) > 0:
			file, ok = entry{mode: "040000", kind: "tree", path: out.Path}, true
		}
	}
	switch {
	case !ok:
		return NotFound("no such file at this commit")
	case !file.regular():
		return BadInput("not a file: " + file.wireType())
	case file.size > githubReadMaxBytes:
		return BadInput("file exceeds remote read limit")
	}
	out.Size = file.size
	body, err := g.fetchBlob(ctx, file.object)
	if err != nil {
		return err
	}
	return readLines(bufio.NewReader(bytes.NewReader(body)), req, out)
}

func (g *GitHubReader) fetchBlob(ctx context.Context, sha string) ([]byte, error) {
	g.mu.Lock()
	if cached, ok := g.blobs[sha]; ok {
		g.mu.Unlock()
		return cached, nil
	}
	g.mu.Unlock()
	raw, err := g.get(ctx, g.repoURL("/git/blobs/"+url.PathEscape(sha)), githubBlobBodyMax)
	if err != nil {
		return nil, classifyRepoError(err)
	}
	var blob struct{ Encoding, Content string }
	if err := json.Unmarshal(raw, &blob); err != nil {
		return nil, err
	}
	var data []byte
	switch blob.Encoding {
	case "base64":
		if data, err = base64.StdEncoding.DecodeString(blob.Content); err != nil {
			return nil, err
		}
	case "utf-8", "":
		data = []byte(blob.Content)
	default:
		return nil, fmt.Errorf("unsupported GitHub blob encoding %q", blob.Encoding)
	}
	g.mu.Lock()
	if g.blobBytes+int64(len(data)) <= githubBlobCacheMax {
		g.blobs[sha] = data
		g.blobBytes += int64(len(data))
	}
	g.mu.Unlock()
	return data, nil
}

func (g *GitHubReader) grep(ctx context.Context, tr *ghTree, re *regexp.Regexp, defaultBranch bool, out *api.RepoRead) error {
	var candidates []entry
	for _, e := range tr.entries {
		if !e.regular() || Denied(e.path) || e.size > grepFileMax {
			continue
		}
		if out.Path != "" && e.path != out.Path && !strings.HasPrefix(e.path, out.Path+"/") {
			continue
		}
		candidates = append(candidates, e)
	}
	if tr.truncated {
		out.Truncated = true
	}
	if len(candidates) > githubGrepMaxFiles {
		narrowed := false
		if defaultBranch {
			if term := searchTerm(re); term != "" {
				if paths, more, err := g.searchCode(ctx, out.Path, term); err == nil {
					filtered := make([]entry, 0, len(paths))
					for _, p := range paths {
						if e, ok := tr.byPath[p]; ok && e.regular() && !Denied(e.path) && e.size <= grepFileMax {
							filtered = append(filtered, e)
						}
					}
					candidates, narrowed = filtered, true
					out.Truncated = out.Truncated || more
				}
			}
		}
		if !narrowed {
			candidates, out.Truncated = candidates[:githubGrepMaxFiles], true
		}
	}
	var files []entry
	budget := int64(githubGrepBudget)
	for _, e := range candidates {
		if len(files) >= githubGrepMaxFiles || budget-e.size < 0 {
			out.Truncated = true
			break
		}
		budget -= e.size
		files = append(files, e)
	}
	grepCtx, cancel := context.WithTimeout(ctx, grepTime)
	defer cancel()
	out.Hits = []api.RepoHit{}
	for _, f := range files {
		body, err := g.fetchBlob(grepCtx, f.object)
		if err != nil {
			if grepCtx.Err() != nil {
				out.Truncated = true
				return nil
			}
			return err
		}
		if bytes.IndexByte(body[:min(len(body), sniffBytes)], 0) >= 0 {
			continue
		}
		if !hits(re, f.path, body, out) {
			return nil
		}
	}
	return nil
}

func (g *GitHubReader) searchCode(ctx context.Context, subPath, term string) ([]string, bool, error) {
	q := term + " repo:" + g.repo
	if subPath != "" {
		q += " path:" + subPath
	}
	raw, err := g.get(ctx, fmt.Sprintf("%s/search/code?q=%s&per_page=%d", g.baseURL, url.QueryEscape(q), githubGrepMaxFiles), 1<<20)
	if err != nil {
		return nil, false, err
	}
	var resp struct {
		TotalCount        int  `json:"total_count"`
		IncompleteResults bool `json:"incomplete_results"`
		Items             []struct{ Path string }
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, false, err
	}
	seen, paths := map[string]bool{}, make([]string, 0, len(resp.Items))
	for _, it := range resp.Items {
		if it.Path != "" && !seen[it.Path] {
			seen[it.Path] = true
			paths = append(paths, it.Path)
		}
	}
	return paths, resp.IncompleteResults || resp.TotalCount > len(resp.Items), nil
}

// searchTerm extracts a safe literal word from re's required prefix to narrow
// GitHub's code search on large repositories without dropping valid matches.
func searchTerm(re *regexp.Regexp) string {
	prefix, _ := re.LiteralPrefix()
	var best, cur strings.Builder
	flush := func() {
		if cur.Len() > best.Len() {
			best.Reset()
			best.WriteString(cur.String())
		}
		cur.Reset()
	}
	for i := 0; i < len(prefix); i++ {
		if c := prefix[i]; unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c)) || c == '_' {
			cur.WriteByte(c)
		} else {
			flush()
		}
	}
	flush()
	if best.Len() < 2 {
		return ""
	}
	return best.String()
}

func escapeSegments(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}
