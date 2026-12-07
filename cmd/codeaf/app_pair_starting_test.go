package main

// A computer that was only just opened has nothing of its own yet, whatever its
// start is still writing, so a pairing code typed in its first moments is
// accepted and not refused as "local work of its own" (codeaf #3007). A
// computer that does hold something of its own is refused in exactly the same
// words as before, however it starts.

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/cell/celltest"
	"github.com/Agent-Field/codeaf/internal/sqliteuri"
	"github.com/Agent-Field/codeaf/internal/syncsetup"
)

// localWorkRefusal is B's refusal when what it holds is not chats: the count
// the sentence names is the one that cannot be read, so it says "local work".
const localWorkRefusal = "This computer has local work of its own. Archived chats still count as local work.\n\n" +
	"Show the code on the computer whose chats you want to sync. To show it here, choose Back, then Add another computer.\n\n" +
	"If the joining computer has its own chats or other saved work, quit WorkAF there and rename its data folder to keep a backup. The default folder is ~/.workaf. Reopen WorkAF and enter the code. The old library stays in the backup."

// e2PairQuestionOrRefusal is the wait for the approving computer's question that
// also watches the joining one: a joining computer that refuses ends the wait at
// once, naming its own words, instead of leaving the test to time out on the
// approving computer that was never asked.
func e2PairQuestionOrRefusal(t *testing.T, wa *actionWire, offer string, wb *actionWire, join string) appwire.Pairing {
	t.Helper()
	var asked appwire.Pairing
	appSyncWait(t, "pair question", func() bool {
		if b := machineCall[appwire.PairGetResult](t, wb, "pair.get", appwire.PairGetParams{ID: join}).Pairing; b != nil && b.State == "failed" {
			t.Fatalf("the joining computer refused before the other one was asked: %+v", b.Error)
		}
		p := machineCall[appwire.PairGetResult](t, wa, "pair.get", appwire.PairGetParams{ID: offer}).Pairing
		if p == nil {
			return false
		}
		if p.State == "failed" {
			t.Fatalf("pair failed: %+v", *p)
		}
		asked = *p
		return p.State == "question"
	})
	return asked
}

// holdDatabaseLocked makes path a database that its creator is writing right
// now: the exclusive lock SQLite takes while it makes a file is held by this
// test until release, which is what a reader of a start's home meets in the
// first moments of every start and for seconds on a starved computer.
func holdDatabaseLocked(t *testing.T, path string) (release func()) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	uri := sqliteuri.File(path)
	query := uri.Query()
	query.Set("_txlock", "exclusive")
	uri.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	var once sync.Once
	release = func() {
		once.Do(func() {
			_ = tx.Rollback()
			_ = db.Close()
		})
	}
	t.Cleanup(release)
	return release
}

// A HOME WHOSE START IS STILL WRITING ACCEPTS A CODE. The reopened computer's
// memory graph is held by the writer that is making it when the code arrives,
// and is let go a moment later: the computer waits for it and asks the other
// one, where it used to refuse as soon as it read the lock.
func TestAppPairReopenedHomeStillBeingWrittenAcceptsACode(t *testing.T) {
	celltest.RequireEngine(t)
	relay := e2Relay(t)
	t.Setenv(syncsetup.URLVar, relay.URL)
	dirA := t.TempDir()
	_, recA, wa := appDeviceBackend(t, dirA)
	defer assertAppPairCopyM9(t, recA)
	dirB := filepath.Join(t.TempDir(), "reopened")
	release := holdDatabaseLocked(t, filepath.Join(dirB, "graph.db"))
	reopened := e2StartAppWithSetup(t, dirB, nil)
	wb := reopened.w
	if fresh := appDeviceList(t, wb); fresh.Mode != appwire.DevicesQuiet {
		t.Fatalf("the reopened profile should start unpaired: %+v", fresh)
	}

	offer := machineCall[appwire.PairResult](t, wa, "pair.start", appwire.PairStartParams{Mode: "offer_code", Name: "A"}).Pairing.ID
	waiting := e2PairWait(t, wa, offer, "waiting")
	join := machineCall[appwire.PairResult](t, wb, "pair.start", appwire.PairStartParams{Mode: "use_code", Code: waiting.Code, Name: "B"}).Pairing.ID
	// Long enough that a refusal on the first read of the lock is certain to have
	// happened first, and short enough to keep the test brief.
	time.AfterFunc(750*time.Millisecond, release)
	e2PairQuestionOrRefusal(t, wa, offer, wb, join)
	machineCall[appwire.PairResult](t, wa, "pair.cancel", appwire.IDParams{ID: offer})
}

// WHAT A HOME HOLDS OF ITS OWN IS STILL REFUSED, in the same words, at the same
// moment, even while its start is writing. The reopened computer keeps a file of
// the person's beside a database that is locked: the refusal does not wait for the
// lock, says "local work" because it is not chats, and the other computer is
// never asked.
func TestAppPairReopenedHomeWithWorkOfItsOwnIsStillRefused(t *testing.T) {
	celltest.RequireEngine(t)
	relay := e2Relay(t)
	t.Setenv(syncsetup.URLVar, relay.URL)
	dirA := t.TempDir()
	_, recA, wa := appDeviceBackend(t, dirA)
	defer assertAppPairCopyM9(t, recA)
	dirB := filepath.Join(t.TempDir(), "reopened")
	if err := os.MkdirAll(dirB, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "my-notes.txt"), []byte("keep this"), 0o600); err != nil {
		t.Fatal(err)
	}
	holdDatabaseLocked(t, filepath.Join(dirB, "graph.db"))
	reopened := e2StartAppWithSetup(t, dirB, nil)
	wb := reopened.w
	appDeviceList(t, wb)

	offer, join := offerAndUse(t, wa, wb)
	started := time.Now()
	wantCannotJoin(t, e2PairWait(t, wb, join, "failed"), localWorkRefusal)
	if waited := time.Since(started); waited > 5*time.Second {
		t.Fatalf("a refusal that was certain took %v", waited)
	}
	if states := pairStates(recA, offer); strings.Contains(strings.Join(states, " "), "question") {
		t.Fatalf("A was asked to approve a computer that holds work of its own: %v", states)
	}
	machineCall[appwire.PairResult](t, wa, "pair.cancel", appwire.IDParams{ID: offer})
}

// A PAIRING THAT IS CANCELLED WHILE THE HOME IS WAITED FOR ENDS AT ONCE, as a
// cancel. The reopened computer's memory graph stays held by its writer; the
// person changes their mind with the code already entered. The worker does not
// sit out the wait, and the pairing ends "cancelled", not in the words a home
// with work of its own is refused in.
func TestAppPairCancelWhileTheHomeIsStillBeingWrittenReturnsAtOnce(t *testing.T) {
	celltest.RequireEngine(t)
	relay := e2Relay(t)
	t.Setenv(syncsetup.URLVar, relay.URL)
	dirA := t.TempDir()
	_, recA, wa := appDeviceBackend(t, dirA)
	defer assertAppPairCopyM9(t, recA)
	dirB := filepath.Join(t.TempDir(), "reopened")
	holdDatabaseLocked(t, filepath.Join(dirB, "graph.db"))
	reopened := e2StartAppWithSetup(t, dirB, nil)
	wb := reopened.w
	appDeviceList(t, wb)

	offer, join := offerAndUse(t, wa, wb)
	// Long enough that B is inside the wait; a refusal on the first read would
	// have ended it already, and is what this checks it did not do.
	time.Sleep(300 * time.Millisecond)
	if b := machineCall[appwire.PairGetResult](t, wb, "pair.get", appwire.PairGetParams{ID: join}).Pairing; b == nil || b.State == "failed" {
		t.Fatalf("the joining computer ended before it was cancelled: %+v", b)
	}
	started := time.Now()
	ended := machineCall[appwire.PairResult](t, wb, "pair.cancel", appwire.IDParams{ID: join}).Pairing
	if waited := time.Since(started); waited > time.Second {
		t.Fatalf("the cancel was waited out for %v", waited)
	}
	if ended.State != "cancelled" || ended.Error != nil {
		t.Fatalf("a cancelled pairing ended as %+v", ended)
	}
	if states := pairStates(recA, offer); strings.Contains(strings.Join(states, " "), "question") {
		t.Fatalf("A was asked to approve a pairing that was cancelled: %v", states)
	}
	machineCall[appwire.PairResult](t, wa, "pair.cancel", appwire.IDParams{ID: offer})
}
