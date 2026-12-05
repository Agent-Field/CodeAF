package identity

import (
	"context"
	"errors"
	"os"
	"time"
)

var (
	startupSettleTimeout = 5 * time.Second
	startupSettlePoll    = 10 * time.Millisecond
)

var rootTransientStartup = []string{
	".tmp-*",
	".config-*.json",
	".credits-*.json",
	".crew-credentials-*.json",
	"device-name.new",
	"notices.json.*",
	"model-catalog-*.json.*",
	"model-catalog.json.*",
	"graph.db-journal",
}

// Joinable accepts startup state plus personal memory and preferences, which
// merge into the new fleet (C30.4). Chats and unknown files still require the
// explicit replacement door; Pristine continues to mean genuinely unused.
func Joinable(home string) (bool, error) {
	return JoinableContext(context.Background(), home)
}

// JoinableContext is [Joinable] with cancellation while waiting for known
// in-flight startup atomic writes or SQLite rollback journals to finish.
// Permanent files with those names still fail closed once the wait expires,
// and any non-transient local work refuses immediately.
func JoinableContext(ctx context.Context, home string) (bool, error) {
	rulesCopy := rules{}
	for key, judge := range startupRules {
		rulesCopy[key] = judge
	}
	rulesCopy["graph.db"] = memoryOnlyGraph
	// These files are relay selection and an identity-bound permission cache.
	// Neither contains work that needs the old identity, and the cached
	// permission cannot apply to the account we join.
	rulesCopy["sync-url"] = regularRelayMetadata
	rulesCopy["sync-storage"] = regularRelayMetadata
	for _, key := range []string{"provider-keys.ledger", "preferences-sync.ledger", "memory-sync.ledger", "teams-sync.ledger", "teams-traffic-sync.ledger", "state-sync.lock"} {
		rulesCopy[key] = never
	}
	check := withinTransient(rulesCopy, rootTransientStartup...)
	deadline := time.Now().Add(startupSettleTimeout)
	for {
		used, err := check(home)
		if !used && err == nil {
			return true, nil
		}
		if !errors.Is(err, errTransientStartup) {
			return false, err
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		timer := time.NewTimer(startupSettlePoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false, ctx.Err()
		case <-timer.C:
		}
	}
}

func memoryOnlyGraph(path string) (bool, error) {
	return databaseWork(path, graphStartupTables(), true)
}

func regularRelayMetadata(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return true, err
	}
	return !info.Mode().IsRegular(), nil
}
