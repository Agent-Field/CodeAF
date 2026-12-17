package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/modelsource"
)

// ── THE ORGANIZATION'S OFFERED MODELS ──────────────────────────────────────
//
// GET /v1/org/models lists the text models the organization's provider offers,
// so an operator without a local provider key on their own computer can choose
// the organization's model. Mounted only on a team organization server with a
// store (never on solo or in-app servers), and restricted to the operator.

const (
	orgModelsTTL          = 10 * time.Minute
	orgModelsCheckTimeout = 5 * time.Second
	orgModelsUnavailable  = "This organization couldn't list its models right now. Try again in a moment."
)

type orgModelsFlight struct {
	done   chan struct{}
	models []api.OrgModel
	err    error
}

type orgModelsCache struct {
	mu        sync.Mutex
	models    []api.OrgModel
	fetchedAt time.Time
	flight    *orgModelsFlight
}

// orgModelsServed reports whether this handler is a team organization server
// with a store (solo and in-app servers leave /v1/org/models unmounted).
func (h *Handler) orgModelsServed() bool {
	return h.config.Store != nil && h.mode() == api.FactoryTeam && h.config.ServedBy != "app"
}

func (h *Handler) orgModelsRoutes() {
	if !h.orgModelsServed() {
		return
	}
	h.route("/v1/org/models", map[string]http.HandlerFunc{http.MethodGet: h.orgModels})
}

func (h *Handler) orgModels(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.orgModelsServed()) || !h.requireOperator(w, r) {
		return
	}
	models, err := h.loadOrgModels(r.Context())
	if err != nil {
		h.fail(w, http.StatusServiceUnavailable, orgModelsUnavailable)
		return
	}
	h.write(w, http.StatusOK, api.OrgModels{
		Provider: modelsource.DefaultID,
		Models:   models,
	})
}

// loadOrgModels returns the cached organization models list or fetches it once
// at a time. Failed fetches are never cached.
func (h *Handler) loadOrgModels(ctx context.Context) ([]api.OrgModel, error) {
	if h.config.OrgModels == nil {
		return nil, errors.New("organization model listing is not configured")
	}
	c := &h.orgModelsCache
	c.mu.Lock()
	if !c.fetchedAt.IsZero() && h.clock().Before(c.fetchedAt.Add(orgModelsTTL)) {
		out := cloneOrgModels(c.models)
		c.mu.Unlock()
		return out, nil
	}
	if f := c.flight; f != nil {
		c.mu.Unlock()
		select {
		case <-f.done:
			if f.err != nil {
				return nil, f.err
			}
			return cloneOrgModels(f.models), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f := &orgModelsFlight{done: make(chan struct{})}
	c.flight = f
	c.mu.Unlock()

	var (
		models []api.OrgModel
		err    error
	)
	done := false
	defer func() {
		c.mu.Lock()
		if !done {
			f.err = errors.New("organization model fetch aborted")
		} else {
			f.models = cloneOrgModels(models)
			f.err = err
			if err == nil {
				c.models = cloneOrgModels(models)
				c.fetchedAt = h.clock()
			}
		}
		c.flight = nil
		close(f.done)
		c.mu.Unlock()
	}()

	models, err = h.config.OrgModels(ctx, h.orgModelKey())
	done = true
	if err != nil {
		return nil, err
	}
	return cloneOrgModels(models), nil
}

func cloneOrgModels(src []api.OrgModel) []api.OrgModel {
	out := make([]api.OrgModel, len(src))
	for i, m := range src {
		out[i] = m
		if m.PromptUSDPerMTok != nil {
			v := *m.PromptUSDPerMTok
			out[i].PromptUSDPerMTok = &v
		}
		if m.CompletionUSDPerMTok != nil {
			v := *m.CompletionUSDPerMTok
			out[i].CompletionUSDPerMTok = &v
		}
	}
	return out
}

// checkOrgSpendingModels verifies default_model and repo_models against the
// organization's catalog when available, normalizing ids to the catalog's own
// spelling. When the catalog cannot be read, the write proceeds unchanged so a
// catalog outage never blocks an admin.
func (h *Handler) checkOrgSpendingModels(ctx context.Context, body *api.SpendingPatch) error {
	if !h.orgModelsServed() {
		return nil
	}
	defaultModel := ""
	if body.DefaultModel != nil {
		defaultModel = strings.TrimSpace(*body.DefaultModel)
	}
	var repoModels map[string]string
	hasRepoModels := false
	if raw := strings.TrimSpace(string(body.RepoModels)); raw != "" && raw != "null" {
		if err := json.Unmarshal(body.RepoModels, &repoModels); err != nil {
			return nil
		}
		for _, m := range repoModels {
			if strings.TrimSpace(m) != "" {
				hasRepoModels = true
				break
			}
		}
	}
	if defaultModel == "" && !hasRepoModels {
		return nil
	}
	loadCtx, cancel := context.WithTimeout(ctx, orgModelsCheckTimeout)
	defer cancel()
	listed, err := h.loadOrgModels(loadCtx)
	if err != nil || len(listed) == 0 {
		return nil
	}
	byLower := make(map[string]string, len(listed))
	for _, m := range listed {
		id := strings.TrimSpace(m.ID)
		if id != "" {
			byLower[strings.ToLower(id)] = id
		}
	}
	if defaultModel != "" {
		canonical, ok := byLower[strings.ToLower(defaultModel)]
		if !ok {
			return fmt.Errorf("%s is not a model this organization offers.", defaultModel)
		}
		body.DefaultModel = &canonical
	}
	if hasRepoModels {
		for _, repo := range slices.Sorted(maps.Keys(repoModels)) {
			trimmed := strings.TrimSpace(repoModels[repo])
			if trimmed == "" {
				continue
			}
			canonical, ok := byLower[strings.ToLower(trimmed)]
			if !ok {
				return fmt.Errorf("%s is not a model this organization offers.", trimmed)
			}
			repoModels[repo] = canonical
		}
		kept, err := json.Marshal(repoModels)
		if err != nil {
			return err
		}
		body.RepoModels = kept
	}
	return nil
}
