package serve

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	gh "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// setupReadiness projects saved facts under the passive request's one caller.
// No lease, job, repository walk or runner heartbeat is started by this read.
func (h *Handler) setupReadiness(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, h.config.Store != nil) {
		return
	}
	st := h.config.Store
	watched, err := st.Repos()
	if h.failed(w, err) {
		return
	}
	out := api.FactorySetupReadiness{WatchedRepos: []string{}}
	keys := append([]string{}, watched...)
	session, _ := h.credential(r)
	saved, err := st.AvailableRepos()
	if h.failed(w, err) {
		return
	}
	// Available repos from another forge grant disclose that grant's scope.
	// Only the session that proves the saved identity and grant can reuse them.
	known := session.profile != nil && session.githubToken != "" && !saved.ReadAt.IsZero() &&
		strings.EqualFold(saved.Identity, session.profile.Handle) &&
		saved.Credential == fmt.Sprintf("%x", sha256.Sum256([]byte(session.githubToken)))
	if !known && session.id != "" && session.githubToken != "" && h.mode() == api.FactoryTeam && !saved.ReadAt.IsZero() {
		grant, err := gh.LoadReadGrant(gh.GrantPath(h.config.TokensPath))
		known = err == nil && !grant.Expired && grant.SessionID == session.id && grant.Login == profileHandle(session) && saved.Credential == grant.Identity() && strings.EqualFold(saved.Identity, grant.Login)
	}
	if known {
		for _, repo := range saved.Repos {
			keys = append(keys, repo.Full)
		}
	}
	allow, filter := h.repoAccess(r, keys)
	out.WatchedRepos = keepNames(watched, allow)
	if !filter {
		out.WatchedRepos = append([]string{}, watched...)
	}
	if known {
		available := []string{}
		for _, repo := range saved.Repos {
			if !filter || allow[strings.ToLower(strings.TrimSpace(repo.Full))] {
				available = append(available, repo.Full)
			}
		}
		out.AvailableRepos, out.AvailableReadAt = &available, &saved.ReadAt
	}
	if h.workers != nil {
		online, need := h.readinessRunnerCounts(h.machineOwners(r, h.machineViewer(r)))
		out.OnlineRunners, out.RunnersNeedProvider = &online, &need
	}
	if h.authFailed(w, r) {
		return
	}
	h.write(w, http.StatusOK, out)
}

// readinessRunnerCounts counts the latest registration of each machine owned
// by one of owners; nil owners counts every machine (the operator's
// [Handler.orgReadiness]).
func (h *Handler) readinessRunnerCounts(owners []string) (online, need int) {
	now, offlineAfter := h.clock(), h.runnerOfflineAfter()
	latest := map[string]registeredWorker{}
	h.workers.mu.RLock()
	defer h.workers.mu.RUnlock()
	for _, row := range h.workers.credentials {
		if owners == nil || len(owners) > 0 && lease.ServerRunner(row.Worker) || slices.Contains(owners, factory.NormalizeHandle(row.Worker.Handle)) {
			old, exists := latest[row.Worker.Machine]
			if !exists || row.Last.After(old.Last) {
				latest[row.Worker.Machine] = row
			}
		}
	}
	for _, row := range latest {
		if row.Asleep || !now.Before(row.Last.Add(offlineAfter)) {
			continue
		}
		switch row.Needs {
		case "":
			online++
		case api.RunnerNeedsProvider:
			need++
		}
	}
	return
}
