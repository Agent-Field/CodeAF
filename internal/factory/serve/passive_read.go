package serve

import (
	"context"
	"net/http"
	"sync"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

type passiveRoute struct{ method, pattern string }
type passiveReadKey struct{}
type passiveCredential func(*http.Request) (accessSession, bool)

// passiveRead is a request's saved-floor projection. It shares one
// credential and caller resolution with the normal authorization checks.
type passiveRead struct {
	handler *Handler
	resolve passiveCredential
	// asksGitHub lets the read ask GitHub whether the caller sees a
	// repository ([Handler.markPassiveReadAskingGitHub]); every other
	// passive read answers from saved sight alone.
	asksGitHub bool

	credentialOnce sync.Once
	session        accessSession
	authenticated  bool

	callerOnce sync.Once
	caller     string
	callerErr  error
}

// markPassiveRead opts a route method out of request-entry floor maintenance.
// Register it when mounting the route. The handler must use the projection
// for job and lease facts and still enforce the normal visibility checks.
func (h *Handler) markPassiveRead(method, pattern string) {
	h.markPassiveReadWithCredential(method, pattern, h.resolveCredential)
}

func (h *Handler) markPassiveReadWithCredential(method, pattern string, resolve passiveCredential) {
	if h.passiveReads == nil {
		h.passiveReads = map[passiveRoute]passiveCredential{}
	}
	h.passiveReads[passiveRoute{method, pattern}] = resolve
}

// markPassiveReadAskingGitHub is [Handler.markPassiveRead] for a route that
// reads GitHub itself (a repository's issues): it skips floor maintenance like
// any passive read, but its repository visibility check still asks GitHub, so
// an unsaved answer reads as GitHub's and not as a missing repository.
func (h *Handler) markPassiveReadAskingGitHub(method, pattern string) {
	h.markPassiveRead(method, pattern)
	if h.passiveGitHub == nil {
		h.passiveGitHub = map[passiveRoute]bool{}
	}
	h.passiveGitHub[passiveRoute{method, pattern}] = true
}

func (h *Handler) bindPassiveRead(r *http.Request) *http.Request {
	if len(h.passiveReads) != 0 {
		_, pattern := h.mux.Handler(r)
		route := passiveRoute{r.Method, pattern}
		if resolve, passive := h.passiveReads[route]; passive {
			return r.WithContext(context.WithValue(r.Context(), passiveReadKey{}, &passiveRead{handler: h, resolve: resolve, asksGitHub: h.passiveGitHub[route]}))
		}
	}
	return r
}

func passiveReadOf(r *http.Request) *passiveRead {
	read, _ := r.Context().Value(passiveReadKey{}).(*passiveRead)
	return read
}

func (p *passiveRead) jobs() ([]factory.Item, error) {
	if p.handler.config.Store == nil {
		return nil, nil
	}
	return p.handler.config.Store.ListReadOnly()
}

func (p *passiveRead) job(id int) (factory.Item, int, error) {
	if p.handler.config.Store == nil {
		return factory.Item{}, 0, store.ErrNotFound
	}
	return p.handler.config.Store.GetReadOnly(id)
}

func (p *passiveRead) leases() ([]lease.Lease, error) {
	if workers := p.handler.workers; workers != nil && workers.desk != nil {
		return workers.desk.LiveReadOnly()
	}
	return nil, nil
}
