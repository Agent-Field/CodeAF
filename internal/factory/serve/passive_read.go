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

type passiveReadPolicy struct {
	resolve passiveCredential
	// Repository issues and routing counts still need current GitHub visibility.
	probeRepos bool
}

// passiveRead is a request's saved-floor projection. It shares one
// credential and caller resolution with the normal authorization checks.
type passiveRead struct {
	handler *Handler
	passiveReadPolicy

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
	h.markPassiveReadWith(method, pattern, passiveReadPolicy{})
}

func (h *Handler) markPassiveReadWith(method, pattern string, policy passiveReadPolicy) {
	if policy.resolve == nil {
		policy.resolve = h.resolveCredential
	}
	if h.passiveReads == nil {
		h.passiveReads = map[passiveRoute]passiveReadPolicy{}
	}
	h.passiveReads[passiveRoute{method, pattern}] = policy
}

func (h *Handler) bindPassiveRead(r *http.Request) *http.Request {
	if len(h.passiveReads) != 0 {
		_, pattern := h.mux.Handler(r)
		if policy, passive := h.passiveReads[passiveRoute{r.Method, pattern}]; passive {
			return r.WithContext(context.WithValue(r.Context(), passiveReadKey{}, &passiveRead{handler: h, passiveReadPolicy: policy}))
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
