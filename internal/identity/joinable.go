package identity

import (
	"context"
	"errors"
	"os"
	"time"
)

// Joinable accepts startup state plus personal memory and preferences, which
// merge into the new fleet (C30.4). Chats and unknown files still require the
// explicit replacement door; Pristine continues to mean genuinely unused.
//
// A HOME THAT IS STILL STARTING IS WAITED FOR, NEVER REFUSED. The app that opened
// it makes its first files in the first moments of its life: a database whose
// creator holds it locked, a file it has not yet renamed into place. A person
// who types a pairing code the moment the app opens would be told "local work of
// its own" for a home that has none, so while the only thing in the way is a
// write in flight (errUnsettled) the home is judged again, and answers as soon as
// the write is done. Anything definite ends the wait at once: work, and a home
// that cannot be read, answer the same moment they always did.
func Joinable(home string) (bool, error) {
	return JoinableContext(context.Background(), home)
}

// JoinableContext is [Joinable] for a caller that can be told to stop: the wait
// for a start's writes ends the moment ctx does, with ctx's own error, so a
// pairing that is cancelled while it waits is not held up by the home and is not
// told the home has work. The first look at the home is always taken, and an
// answer that needs no waiting is given whatever ctx says.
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
	judgeHome := within(rulesCopy)
	// A home that is not there is not starting: it is the caller's mistake, and
	// is reported at once.
	if _, err := os.Lstat(home); err != nil {
		return false, err
	}
	until := time.Now().Add(joinableWait)
	for {
		used, err := judgeHome(home)
		if !used && err == nil {
			return true, nil
		}
		if !errors.Is(err, errUnsettled) || !time.Now().Before(until) {
			return false, err
		}
		if stopped := ctx.Err(); stopped != nil {
			return false, stopped
		}
		pause := time.NewTimer(joinableEvery)
		select {
		case <-ctx.Done():
			pause.Stop()
			return false, ctx.Err()
		case <-pause.C:
		}
	}
}

// joinableWait bounds the wait for a home's start-up writes. A database is made
// in a fraction of a second on a quiet computer and in a few on a starved one;
// automations' own store waits up to ten seconds for the same lock before it gives
// up, so a lock held longer than that is not a start but a fault, and the home is
// refused as it always was rather than waited on forever. joinableEvery is how
// often it is asked again.
var (
	joinableWait  = 10 * time.Second
	joinableEvery = 20 * time.Millisecond
)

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
