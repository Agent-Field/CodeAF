package main

import (
	"context"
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
	if err := h.read(ctx, id, "/v1/me", appFactorySmall, &me); err != nil {
		return appwire.FactoryRunnerJoinCommand{}, err
	}
	if err := h.staleCredential(id, token); err != nil {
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
	factory string
	cancel  context.CancelFunc
	done    chan struct{}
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
	me, err := b.FactoryMe(ctx, id)
	if err != nil {
		return appwire.FactoryRunnerRegistration{}, err
	}
	if token == "" || me.Handle == "" {
		return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeForbidden, "sign in as a person before starting a runner")
	}
	floor, err := store.Open(v3FactoryRoot())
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
	if active := h.registeredRunner; active != nil {
		if active.factory == id {
			return started, nil
		}
		return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeBusy, "this computer already runs a factory in this engine")
	}
	release, ok := floor.TryWorker()
	if !ok {
		return appwire.FactoryRunnerRegistration{}, appwire.Errorf(appwire.CodeBusy, "another runner holds this computer's factory worker")
	}
	dir, _ := os.Getwd()
	runCtx, cancel := context.WithCancel(context.Background())
	run := &appRegisteredRunner{factory: id, cancel: cancel, done: make(chan struct{})}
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
			for {
				select {
				case <-runCtx.Done():
					return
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
