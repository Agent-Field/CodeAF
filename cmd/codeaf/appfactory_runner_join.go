package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/guard"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func (b *appBackend) FactoryRunnerJoinCommand(ctx context.Context, id string) (appwire.FactoryRunnerJoinCommand, error) {
	h := b.factoryHub()
	row, token, err := h.credentialed(ctx, id)
	if err != nil {
		return appwire.FactoryRunnerJoinCommand{}, err
	}
	var me api.Me
	if err := h.readWithCredential(ctx, row, token, "/v1/me", appFactorySmall, &me); err != nil {
		return appwire.FactoryRunnerJoinCommand{}, err
	}
	if me.Mode != api.FactorySolo && me.Handle == "" {
		return appwire.FactoryRunnerJoinCommand{}, appwire.Errorf(appwire.CodeForbidden, "sign in as a person before joining a runner")
	}
	return appwire.FactoryRunnerJoinCommand{
		Argv:       []string{"codeaf", "runner", "join", row.URL, "--token", ""},
		SessionArg: 5,
		JoinLink:   me.InviteAvailable && me.GitHubSignInAvailable,
	}, nil
}

// appRegisteredRunner owns the same worker election as the CLI and local
// factory. The sign-in authorizing this runner is held only by the app hub.
type appRegisteredRunner struct {
	factory    string
	credential [32]byte
	sessionID  string
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
}

func (b *appBackend) FactoryRunnerRegister(ctx context.Context, id string) (appwire.FactoryRunnerRegistration, error) {
	started := appwire.FactoryRunnerRegistration{State: "starting"}
	if id == appLocalID {
		_, err := b.FactoryLocalRun(ctx, "")
		return started, err
	}
	h := b.factoryHub()
	row, token, err := h.credentialed(ctx, id)
	if err != nil {
		return appwire.FactoryRunnerRegistration{}, err
	}
	var me api.Me
	if err := h.readWithCredential(ctx, row, token, "/v1/me", appFactorySmall, &me); err != nil {
		return appwire.FactoryRunnerRegistration{}, err
	}
	if token == "" || me.Handle == "" || me.SessionID == "" {
		return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeForbidden, "sign in as a person before starting a runner")
	}
	if !me.RunnerSessionBinding {
		return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeForbidden, "this Factory did not confirm it can bind a runner to your current sign-in")
	}
	return h.startRegisteredRunner(ctx, row, token, me, "", false)
}

func (h *appFactoryHub) startRegisteredRunner(ctx context.Context, row appFactoryRow, token string, me api.Me, key string, restoring bool) (appwire.FactoryRunnerRegistration, error) {
	h.runnerMu.Lock()
	defer h.runnerMu.Unlock()
	id := row.ID
	started := appwire.FactoryRunnerRegistration{State: "starting"}
	root := v3FactoryRoot()
	if row.Hosted {
		// An app-hosted organization owns a separate floor and slot pool.
		// Elect its worker on that floor so Personal keeps its own worker.
		root = hostedOrgRoot(id)
	}
	floor, err := store.Open(root)
	if err != nil {
		return appwire.FactoryRunnerRegistration{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || ctx.Err() != nil {
		return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeClosed, "the engine stopped the runner request")
	}
	if h.tokenLocked(id) != token {
		return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeSignedOut, "the sign-in changed; open the Factory again")
	}
	remember := func() error {
		if key == "" {
			return nil
		}
		if restoring {
			for _, saved := range h.rows {
				if saved.ID == id && saved.Fallback == key {
					return nil
				}
			}
			return appwire.Errorf(appwire.CodeForbidden, "personal runner authorization changed")
		}
		return h.saveFallbackLocked(id, key)
	}
	credential := sha256.Sum256([]byte(token))
	if active := h.registeredRunner; active != nil {
		if active.factory == id {
			if active.credential == credential && active.sessionID == me.SessionID && active.ctx.Err() == nil {
				return started, remember()
			}
			active.cancel()
			return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeBusy, "the previous registration is stopping; retry when it has stopped")
		}
		return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeBusy, "this computer already runs a factory in this engine")
	}
	release, ok := floor.TryWorker()
	if !ok {
		return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeBusy, "another runner holds this computer's factory worker")
	}
	if err := remember(); err != nil {
		release()
		return appwire.FactoryRunnerRegistration{}, err
	}
	dir, _ := os.Getwd()
	runCtx, cancel := context.WithCancel(context.Background())
	run := &appRegisteredRunner{factory: id, credential: credential, sessionID: me.SessionID, ctx: runCtx, cancel: cancel, done: make(chan struct{})}
	h.registeredRunner = run
	host := &appFactoryHost{ctx: runCtx, floor: floor, workspace: factoryHostWorkspace(dir), profile: config.ProfileDir(), pin: factoryWorkerParent, transientWorkerCredentials: true}
	guard.Go("app/attached factory runner", func() {
		defer func() {
			release()
			h.mu.Lock()
			defer h.mu.Unlock()
			h.registeredRunner = nil
			close(run.done)
		}()
		watchDone := make(chan struct{})
		guard.Go("app/attached runner credential", func() {
			defer close(watchDone)
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			revalidate := time.NewTicker(5 * time.Second)
			defer revalidate.Stop()
			for {
				select {
				case <-runCtx.Done():
					return
				case <-revalidate.C:
					if h.runnerSessionEnded(runCtx, row.URL, token, me.SessionID) {
						cancel()
						return
					}
				case <-tick.C:
					if h.tokenFor(id) != token {
						cancel()
						return
					}
				}
			}
		})
		defer func() { cancel(); <-watchDone }()
		host.runWorker(runCtx, factoryTarget{row.URL, token}, nil)
	})
	return started, nil
}

func (h *appFactoryHub) runnerSessionEnded(ctx context.Context, origin, token, sessionID string) bool {
	reply, err := h.send(ctx, origin, token, http.MethodGet, api.RunnerSessionPath, nil, appFactorySmall, nil)
	if err != nil {
		return false
	}
	switch reply.status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return true
	case http.StatusOK:
		var live api.RunnerSession
		return json.Unmarshal(reply.body, &live) == nil && live.SessionID != "" && live.SessionID != sessionID
	}
	return false
}

func (h *appFactoryHub) registeredRunnerSnapshot() *appRegisteredRunner {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.registeredRunner
}

func (h *appFactoryHub) stopRegisteredRunner() {
	if active := h.registeredRunnerSnapshot(); active != nil {
		active.cancel()
		<-active.done
	}
}
