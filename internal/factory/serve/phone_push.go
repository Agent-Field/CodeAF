package serve

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"time"

	"github.com/Agent-Field/codeaf/internal/phonepush"
)

// phonePushSession carries a freshly checked session into the same visibility
// gates as the foreground phone feed, without saving a reusable bearer.
type phonePushSession struct{}

func (h *Handler) initPhonePush() {
	h.route("/v1/phone/push", map[string]http.HandlerFunc{
		http.MethodPut: h.orgPhonePush, http.MethodDelete: h.orgPhonePush,
	})
}

func (h *Handler) startPhonePush() {
	if h.config.Push == nil || h.config.Store == nil || h.seam.Load == nil {
		return
	}
	h.phonePush = &phonepush.Store{Root: filepath.Join(h.config.Store.Root(), "phone-push"), Sender: h.config.Push}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	h.stopPhonePush = func() {
		cancel()
		<-done
	}
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.orgPushRound(ctx)
			}
		}
	}()
}

func (h *Handler) orgPhonePush(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, h.phonePush != nil) {
		return
	}
	if bearer(r) == "" {
		h.fail(w, http.StatusUnauthorized, "a signed-in phone bearer is required")
		return
	}
	session, ok := h.liveSession(r, bearer(r))
	if h.authFailed(w, r) {
		return
	}
	if !ok || session.profile == nil {
		h.fail(w, http.StatusUnauthorized, "a signed-in phone bearer is required")
		return
	}
	scope := sessionHash(bearer(r))
	var err error
	if r.Method == http.MethodDelete {
		err = h.phonePush.Revoke(scope)
	} else {
		var p phonepush.Registration
		if !h.decode(w, r, &p, false) {
			return
		}
		if !p.Valid() || p.QuietUntil.After(h.clock().Add(30*24*time.Hour)) {
			h.fail(w, http.StatusUnprocessableEntity, "bad_call")
			return
		}
		err = h.phonePush.Register(scope, p)
	}
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, map[string]int{"v": phonepush.Version})
	}
}

func (h *Handler) orgPushRound(ctx context.Context) {
	scopes, err := h.phonePush.Scopes()
	if err != nil {
		log.Printf("phone push registrations unavailable: %v", err)
		return
	}
	for _, scope := range scopes {
		if ctx.Err() != nil {
			return
		}
		if err := h.orgPushView(ctx, scope); err != nil {
			log.Printf("phone push delivery unavailable: %v", err)
		}
	}
}

func (h *Handler) orgPushView(ctx context.Context, scope string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "/v1/phone/changes", nil)
	if err != nil {
		return err
	}
	request = authRequest(request)
	auth := request.Context().Value(authErrorKey{}).(*authErrorState)
	auth.hadSession = true
	session, ok := h.readSessionHash(request, scope, false)
	if !ok {
		if errors.Is(auth.err, errSessionEnded) || errors.Is(auth.err, errGitHubExpired) {
			return h.phonePush.Revoke(scope)
		}
		return auth.err
	}
	if session.profile == nil {
		return h.phonePush.Revoke(scope)
	}
	request = request.WithContext(context.WithValue(request.Context(), phonePushSession{}, session))
	now := h.clock()
	rows, _, err := h.phoneOrgRows(request, now)
	if err != nil {
		return err
	}
	if auth.err != nil {
		return auth.err
	}
	return h.phonePush.Reconcile(ctx, scope, rows, now)
}
