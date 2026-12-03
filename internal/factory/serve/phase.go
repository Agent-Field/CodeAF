package serve

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// markPreMutation is true for the routes whose handlers clear the phase marker
// (api.PhaseHeader) before their first requested change. ONLY these routes
// carry it: a route that is not listed here, or a handler that forgets to call
// clearPhase, can never claim a refusal wrote nothing, so a new mutating route
// is uncertain-on-failure to its clients until it is added deliberately.
func markPreMutation(r *http.Request) bool {
	// Organization access changes commit in SQLite before their change events are sent.
	if r.Method == http.MethodPut && r.URL.Path == "/v1/org/policy" {
		return true
	}
	if r.Method == http.MethodPost && r.URL.Path == "/v1/resources" {
		return true
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/v1/resources/"); ok {
		parts := strings.Split(rest, "/")
		if len(parts) >= 3 && parts[0] != "" && parts[1] != "" && parts[2] == "grants" {
			if r.Method == http.MethodPost && len(parts) == 3 ||
				r.Method == http.MethodDelete && len(parts) == 4 && parts[3] != "" {
				return true
			}
		}
	}
	// The factory's own copy of one repository's steps, saved or stopped:
	// exactly /v1/repos/{owner}/{repo}/pipeline/factory-copy.
	if r.Method == http.MethodPut || r.Method == http.MethodDelete {
		if rest, ok := strings.CutPrefix(r.URL.Path, "/v1/repos/"); ok {
			if name, ok := strings.CutSuffix(rest, "/pipeline/factory-copy"); ok {
				owner, repo, two := strings.Cut(name, "/")
				if two && owner != "" && repo != "" && !strings.Contains(repo, "/") {
					return true
				}
			}
		}
	}
	// The factory's spending defaults: exactly /v1/spending.
	if r.Method == http.MethodPatch && r.URL.Path == "/v1/spending" {
		return true
	}
	switch r.Method {
	case http.MethodPost:
		// A job create, with or without its GitHub issue: exactly /v1/jobs
		// and /v1/issues. Its marker also decides whether a keyed answer is
		// kept ([keepReplay]).
		return r.URL.Path == "/v1/access/links" || r.URL.Path == "/v1/access/revoke-sessions" ||
			r.URL.Path == "/v1/jobs" || r.URL.Path == "/v1/issues"
	case http.MethodPut:
		// The factory's own rules, its routing table and its pipeline
		// library: exactly /v1/rules, /v1/routes and /v1/pipeline-library.
		if r.URL.Path == "/v1/rules" || r.URL.Path == "/v1/routes" || r.URL.Path == "/v1/pipeline-library" {
			return true
		}
		// One runner's settings: exactly /v1/runners/{runner}.
		if rest, ok := strings.CutPrefix(r.URL.Path, "/v1/runners/"); ok {
			return rest != "" && !strings.Contains(rest, "/")
		}
		// Whose one runner is: exactly /v1/org/runners/{runner}.
		if rest, ok := strings.CutPrefix(r.URL.Path, "/v1/org/runners/"); ok {
			return rest != "" && !strings.Contains(rest, "/")
		}
		// One repository's power switch: exactly /v1/repos/{owner}/{repo}. The
		// whole-list door (PUT /v1/repos) and anything deeper are not marked.
		rest, ok := strings.CutPrefix(r.URL.Path, "/v1/repos/")
		owner, repo, two := strings.Cut(rest, "/")
		return ok && two && owner != "" && repo != "" && !strings.Contains(repo, "/")
	case http.MethodDelete:
		rest, ok := strings.CutPrefix(r.URL.Path, "/v1/access/links/")
		if ok && rest != "" && !strings.Contains(rest, "/") {
			return true
		}
		// One repository removed from the factory: exactly /v1/repos/{owner}/{repo}.
		if rest, ok := strings.CutPrefix(r.URL.Path, "/v1/repos/"); ok {
			if owner, repo, two := strings.Cut(rest, "/"); two && owner != "" && repo != "" && !strings.Contains(repo, "/") {
				return true
			}
		}
		rest, ok = strings.CutPrefix(r.URL.Path, "/v1/me/sessions/")
		return ok && rest != "" && rest != "signout-others" && !strings.Contains(rest, "/")
	}
	return false
}

// clearPhase is called immediately before a handler's first requested change.
func clearPhase(w http.ResponseWriter) { w.Header().Del(api.PhaseHeader) }
