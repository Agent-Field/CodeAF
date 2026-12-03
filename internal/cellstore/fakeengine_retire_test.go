package cellstore

import (
	"path/filepath"
	"strings"
	"testing"
)

// A FAKE ENGINE'S FIXTURE OWES THE GROUP COMMIT NOTHING ONCE ITS TEST ENDS. The
// background flush is the process's, and a debt left for a fixture's store
// takes that store's operation lock after the test, recreating its folder
// while the test's temporary folder is being removed.
func TestAFakeEngineFixtureRetiresItsEngineDebt(t *testing.T) {
	var root string
	t.Run("fixture", func(t *testing.T) {
		c := newCell(t)
		e := (&fakeEngine{}).engine(t)
		root = e.DataRoot
		if _, err := e.Seal(t.Context(), c, TurnInfo{}); err != nil {
			t.Fatal(err)
		}
	})
	engineCommits.Lock()
	defer engineCommits.Unlock()
	for _, debt := range engineCommits.cells {
		if debt.target.DataDir == root || strings.HasPrefix(debt.target.DataDir, root+string(filepath.Separator)) {
			t.Fatalf("the fixture's store %s is still owed a flush", debt.target.DataDir)
		}
	}
}
