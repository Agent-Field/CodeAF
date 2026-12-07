package serve

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/githubcalls"
)

// callerHandle resolves credentials before consulting the host's GitHub login.
// A token with no signed-in profile is the factory owner.
func (h *Handler) callerHandle(r *http.Request) (string, error) {
	if read := passiveReadOf(r); read != nil {
		read.callerOnce.Do(func() { read.caller, read.callerErr = h.resolveCallerHandle(r) })
		return read.caller, read.callerErr
	}
	return h.resolveCallerHandle(r)
}

func (h *Handler) resolveCallerHandle(r *http.Request) (string, error) {
	if call, ok := agentCallOf(r); ok {
		return call.handle, nil
	}
	if r.Context().Value(workerKey{}) != nil {
		return requestWorker(r).Handle, nil
	}
	if session, ok := h.credential(r); ok {
		if session.profile != nil {
			return session.profile.Handle, nil
		}
	}
	return h.seam.PersonHandle(r.Context())
}

func (h *Handler) meBody(profile api.Profile, id string) api.Me {
	if profile.Scopes == nil {
		profile.Scopes = []string{}
	}
	return api.Me{Factory: h.factoryNow(), CodeafVersion: h.factoryNow().Version, Contract: api.Contract,
		Profile: profile, SessionID: id, Mode: h.mode(), Runners: []api.Runner{}, Machines: []api.Machine{}, TakesUnassigned: map[string]bool{},
		Access: h.accessMode(), PollingEvery: h.pollingEvery(), ServedBy: h.servedBy(), Teams: []string{}}
}

func (h *Handler) teamAllows(handle string) bool {
	if len(h.config.Team) == 0 {
		return true
	}
	for _, member := range h.config.Team {
		if factory.NormalizeHandle(member) == handle {
			return true
		}
	}
	return false
}

// flowCaller binds an exchange to the credential that requested it. The device
// code is a second secret, so even two local clients cannot guess each other's flow.
func flowCaller(r *http.Request) [32]byte {
	if token := bearer(r); token != "" {
		return sha256.Sum256([]byte("bearer:" + token))
	}
	if cookie, err := r.Cookie(accessCookieName); err == nil {
		return sha256.Sum256([]byte("cookie:" + cookie.Value))
	}
	return sha256.Sum256([]byte("loopback"))
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, r *http.Request, credential string, session accessSession) {
	http.SetCookie(w, &http.Cookie{Name: accessCookieName, Value: credential, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secureRequest(r),
		MaxAge: int(accessSessionTTL.Seconds()), Expires: session.expires})
}

// githubJSON only speaks to GitHub's fixed URLs and does not follow redirects
// with credentials. Tests replace the transport, never the published endpoint.
func (h *Handler) githubJSON(r *http.Request, method, endpoint, body, token string, out any) error {
	req, err := http.NewRequestWithContext(r.Context(), method, endpoint, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "codeaf-factory")
	if body != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := h.githubClient()
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub sign-in is unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		// OAuth failures may carry a stable error code even with HTTP 400.
		// Keep that code for refresh while the status still rejects the call.
		_ = decodeGitHub(response.Body, out)
		return githubStatusError(response.StatusCode)
	}
	return decodeGitHub(response.Body, out)
}

// githubStatusError retains the status without retaining response secrets.
type githubStatusError int

func (s githubStatusError) Error() string {
	return fmt.Sprintf("GitHub sign-in returned HTTP %d", s)
}

// githubClient is the one HTTP client every GitHub call uses. Tests replace
// the transport and keep the published URLs. Redirects are not followed, so
// a credential cannot be replayed onto a different host.
func (h *Handler) githubClient() http.Client {
	client := http.Client{Timeout: githubTimeout}
	if h.config.GitHubHTTPClient != nil {
		client = *h.config.GitHubHTTPClient
	}
	if client.Timeout == 0 {
		client.Timeout = githubTimeout
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Transport = githubcalls.Transport(client.Transport)
	return client
}

// githubStatus is a GitHub status code. A transport failure is an error;
// 404 and 403 are answers, not failures, so the caller can cache them.
func (h *Handler) githubStatus(r *http.Request, method, endpoint, token string) (int, error) {
	req, err := http.NewRequestWithContext(r.Context(), method, endpoint, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "codeaf-factory")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := h.githubClient()
	response, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	return response.StatusCode, nil
}

func (h *Handler) signedInMember(r *http.Request, viewer string) bool {
	if _, agent := agentCallOf(r); agent || isBotCall(r) {
		return false
	}
	s, ok := h.credential(r)
	return ok && s.profile != nil && s.profile.Handle == viewer
}
