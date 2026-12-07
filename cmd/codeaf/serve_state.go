package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/syncsetup"
)

// startServeKeeping maintains live chat transfer for the serving process.
// Home-state sync and presence still require syncsetup.ServeStateVar.
func startServeKeeping(ctx context.Context, service string) func() {
	return serveKeeping(ctx, service, syncsetup.ServeKeepsState())
}

// serveKeeping is startServeKeeping with the decision made. With keep false
// permission discovery and the gated live chat transfer worker still run.
func serveKeeping(ctx context.Context, service string, keep bool) func() {
	dir := home.Dir()
	stopStorage := syncsetup.StartStorageRefresh(ctx, dir)
	// A short-lived chat process can publish frames for this computer. Keep
	// their files door available here after that process exits.
	stopLive := syncsetup.StartLiveTransfer(ctx, dir)
	stopTransfer := func() {
		stopLive()
		stopStorage()
	}
	if !keep {
		return stopTransfer
	}
	joinState := startServeHomeState(ctx, dir, func(err error) {
		fmt.Fprintln(os.Stderr, "could not sync this machine's saved keys and settings:", err)
	})
	presenceCtx, stopPresence := context.WithCancel(ctx)
	presenceDone := make(chan struct{})
	guard.Go("serve/presence", func() { defer close(presenceDone); keepServePresence(presenceCtx, service) })
	return func() {
		stopPresence()
		<-presenceDone
		joinState()
		stopTransfer()
	}
}

// startServeHomeState gives the serving process one home-state worker and a
// join. Its first round runs asynchronously so a slow relay cannot delay serving.
func startServeHomeState(ctx context.Context, home string, report func(error)) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	guard.Go("serve/home-state", func() {
		defer close(done)
		syncsetup.RunHomeState(ctx, home, report)
	})
	return func() { cancel(); <-done }
}
