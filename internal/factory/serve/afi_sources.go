package serve

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var afiGitHubLogin = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}$`)

func (h *Handler) afiSources(w http.ResponseWriter, r *http.Request) {
	v, ok := h.afiViewer(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("space") != "org" {
		h.fail(w, http.StatusUnprocessableEntity, "select org space")
		return
	}
	all, err := h.config.Store.AfiViewers()
	if h.failed(w, err) {
		return
	}
	snapshot := r.URL.Path == "/v1/afi/sources/snapshot"
	session, _ := h.credential(r)
	watched, err := h.config.Store.Repos()
	if h.failed(w, err) {
		return
	}
	out := []factory.AfiSource{}
	for _, name := range []string{"github", "mail", "slack", "calendar"} {
		row := all[v.Handle].Sources[name]
		row.Space, row.Source = "org", name
		row.ReadScopes = []string{}
		switch {
		case name != "github":
			if err := h.afiConnectedSource(r, v.Handle, all[v.Handle].Connections[name], &row, snapshot); err != nil {
				h.afiReply(w, nil, err)
				return
			}
		case session.githubToken == "" || session.profile == nil:
			row.Error = "reconnect GitHub to read mentions"
		default:
			row.ReadScopes = afiGitHubReadScopes(session)
			row.Repositories = slices.DeleteFunc(slices.Clone(row.Repositories), func(repo string) bool {
				return !afiWatchedRepo(watched, repo)
			})
			if snapshot && row.Watch {
				ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
				row.Mentions, err = h.afiMentions(r.WithContext(ctx), session.githubToken, row.Repositories, row.MentionFilters)
				cancel()
				if err != nil {
					row.Error = err.Error()
				} else {
					row.Error, row.SyncedAt = "", h.clock()
				}
				if err := h.recordAfiSourceRead(v.Handle, row); err != nil {
					h.afiReply(w, nil, err)
					return
				}
			}
		}
		if name == "github" && row.Error != "" && (session.githubToken == "" || session.profile == nil) {
			row.Repositories = nil
			row.MentionFilters = nil
		}
		out = append(out, row)
	}
	h.write(w, http.StatusOK, struct {
		Sources []factory.AfiSource `json:"sources"`
	}{out})
}

func afiGitHubReadScopes(session accessSession) []string {
	scopes := []string{}
	if session.githubToken != "" && session.profile != nil {
		for _, scope := range session.profile.Scopes {
			if scope == "repo" || scope == "public_repo" {
				scopes = append(scopes, scope)
			}
		}
	}
	return scopes
}

func (h *Handler) recordAfiSourceRead(viewer string, row factory.AfiSource) error {
	return h.config.Store.EditAfi(viewer, func(state *store.AfiViewer) error {
		cur := state.Sources[row.Source]
		if cur.Rev != row.Rev || !cur.Watch {
			return errAfiRevision
		}
		cur.Error = row.Error
		if row.SyncedAt.After(cur.SyncedAt) {
			cur.SyncedAt = row.SyncedAt
		}
		state.Sources[row.Source] = cur
		// The account is kept on the grant it was read under, so a replaced
		// or revoked grant never carries the old mailbox's address.
		if c := row.Connection; c != nil && c.Account != "" {
			if g, ok := state.Connections[row.Source]; ok && g.ID == c.ID && g.Rev == c.Rev {
				g.Account = c.Account
				state.Connections[row.Source] = g
			}
		}
		return nil
	})
}

func afiWatchedRepo(watched []string, repo string) bool {
	return slices.ContainsFunc(watched, func(candidate string) bool { return strings.EqualFold(candidate, repo) })
}

func (h *Handler) afiSourcesConfigure(w http.ResponseWriter, r *http.Request) {
	v, ok := h.afiViewer(w, r)
	if !ok {
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	var body factory.AfiSourceSettings
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Space == "org" && afiOAuthSource(body.Source) {
		h.afiConfigureConnectedSource(w, v.Handle, rev, body)
		return
	}
	if body.Space != "org" || body.Source != "github" || body.ConnectionID != "" || len(body.SlackFilters) != 0 || body.Timezone != "" || len(body.Repositories) > 5 ||
		len(body.MentionFilters) > 3 || body.Watch && (len(body.Repositories) == 0 || len(body.MentionFilters) == 0) {
		h.fail(w, http.StatusUnprocessableEntity, "configure GitHub in org space with up to five repositories and three mention filters")
		return
	}
	session, _ := h.credential(r)
	if !body.Watch {
		body.Repositories, body.MentionFilters = nil, nil
	} else {
		if session.githubToken == "" || session.profile == nil {
			h.fail(w, http.StatusForbidden, "connect GitHub as this viewer before watching")
			return
		}
		watched, err := h.config.Store.Repos()
		if h.failed(w, err) {
			return
		}
		for i, repo := range body.Repositories {
			if !store.RepoName(repo) || !afiWatchedRepo(watched, repo) {
				h.fail(w, http.StatusNotFound, "repository not found")
				return
			}
			body.Repositories[i] = strings.ToLower(repo)
		}
		for i, login := range body.MentionFilters {
			if !afiGitHubLogin.MatchString(login) {
				h.fail(w, http.StatusUnprocessableEntity, "mention filters are GitHub handles")
				return
			}
			body.MentionFilters[i] = strings.ToLower(login)
		}
		slices.Sort(body.Repositories)
		slices.Sort(body.MentionFilters)
		body.Repositories = slices.Compact(body.Repositories)
		body.MentionFilters = slices.Compact(body.MentionFilters)
	}
	out := factory.AfiSource{AfiSourceSettings: body, Rev: rev + 1, ReadScopes: afiGitHubReadScopes(session)}
	err := h.config.Store.EditAfi(v.Handle, func(state *store.AfiViewer) error {
		if state.Sources[body.Source].Rev != rev {
			return errAfiRevision
		}
		if state.Sources == nil {
			state.Sources = map[string]factory.AfiSource{}
		}
		state.Sources[body.Source] = out
		return nil
	})
	h.afiReply(w, out, err)
}

func (h *Handler) afiMentions(r *http.Request, token string, repositories, filters []string) ([]factory.AfiMention, error) {
	out := []factory.AfiMention{}
	seen := map[factory.AfiMention]bool{}
	for _, repo := range repositories {
		for _, login := range filters {
			query := "repo:" + repo + " mentions:" + login
			var result struct {
				Incomplete bool `json:"incomplete_results"`
				Total      int  `json:"total_count"`
				Items      []struct {
					Number        int    `json:"number"`
					RepositoryURL string `json:"repository_url"`
				} `json:"items"`
			}
			err := h.githubJSON(r, http.MethodGet, "https://api.github.com/search/issues?per_page=50&q="+url.QueryEscape(query), "", token, &result)
			if err != nil {
				return nil, errors.New("GitHub could not read the watched mentions")
			}
			if result.Incomplete || result.Total > len(result.Items) || len(result.Items) > 50 {
				return nil, errors.New("GitHub mention results are incomplete")
			}
			for _, item := range result.Items {
				if item.Number <= 0 || !strings.EqualFold(item.RepositoryURL, "https://api.github.com/repos/"+repo) {
					continue
				}
				mention := factory.AfiMention{Repository: repo, Number: item.Number}
				if !seen[mention] {
					out = append(out, mention)
					seen[mention] = true
				}
			}
		}
	}
	return out, nil
}
