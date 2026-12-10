package store

import (
	"os"
	"testing"
)

func TestCachedWorkstreamDatabaseStatsOutsideRegistryLock(t *testing.T) {
	st := open(t)
	want, err := st.wsDB(true)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	st.workstreamStat = func(path string) (os.FileInfo, error) {
		calls++
		if !workstreamDBs.TryLock() {
			t.Error("cached database stat holds the process-wide registry lock")
		} else {
			workstreamDBs.Unlock()
		}
		return os.Stat(path)
	}
	for range 20 {
		got, err := st.wsDB(false)
		if err != nil || got != want {
			t.Fatalf("cached database changed: %p, %v", got, err)
		}
	}
	if calls != 20 {
		t.Fatalf("cached database stats = %d, want 20", calls)
	}
}
