package serve

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// GET /v1/repos/{owner}/{repo}/pipeline/last-change says who last changed the
// pipeline file on the default branch, and when (api.PipelineLastChange). It
// keeps edit-source's rules: the caller's own GitHub credential (a solo host
// may use its profile token), the same fixed origin and limits, no query from
// the caller, and ONE GET, commits?path=.codeaf/factory.yaml&per_page=1, which
// GitHub answers for the default branch. Nothing is written.
func (h *Handler) pipelineLastChange(w http.ResponseWriter, r *http.Request) {
	owner, repo, ok := h.splitRepo(w, r)
	if !ok {
		return
	}
	f := &pipelinePRFlow{h: h, w: w, r: r, owner: owner, repo: repo,
		repoAt: "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)}
	if r.URL.RawQuery != "" {
		f.sourceFail(422, api.PipelineEditStageRequest, 0, "this read takes no query")
		return
	}
	f.token, f.viaSes = h.personGitHubToken(r)
	if f.token == "" {
		f.sourceFail(401, api.PipelineEditStageCredential, 0, "Reconnect GitHub to read the pipeline's history")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), pipelinePRTimeout)
	defer cancel()
	f.ctx = ctx

	var commits []struct {
		SHA    string `json:"sha"`
		Commit struct {
			Author struct {
				Name string    `json:"name"`
				Date time.Time `json:"date"`
			} `json:"author"`
		} `json:"commit"`
		Author *struct {
			Login string `json:"login"`
		} `json:"author"`
	}
	if !f.sourceRead(api.PipelineEditStageFile, f.repoAt+"/commits?path="+url.QueryEscape(factory.PipelineFile)+"&per_page=1", &commits) {
		return
	}
	out := api.PipelineLastChange{Factory: h.factory, Repo: owner + "/" + repo, Path: factory.PipelineFile, State: api.PipelineEditMissing}
	if len(commits) > 0 {
		c := commits[0]
		sha := strings.ToLower(c.SHA)
		if !gitCommitSHA.MatchString(sha) || c.Commit.Author.Date.IsZero() {
			f.sourceFail(502, api.PipelineEditStageFile, 0, "GitHub returned an unreadable history for "+factory.PipelineFile)
			return
		}
		at := c.Commit.Author.Date.UTC()
		out.State, out.SHA, out.At = api.PipelineEditFile, sha, &at
		out.ByName = lastChangeName(c.Commit.Author.Name)
		if c.Author != nil && githubLogin.MatchString(c.Author.Login) {
			out.By = c.Author.Login
		}
	}
	h.write(w, http.StatusOK, out)
}

var githubLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// lastChangeName is a commit author's name made safe to show: one line, no
// control characters, at most 100 characters.
func lastChangeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100])
	}
	return s
}
