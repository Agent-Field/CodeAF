package knowledge

import (
	"context"
	"testing"
)

// THE LIBRARY SAYS WHEN LEARNING LAST RAN: the snapshot's build carries the
// time its last build ended, and nothing before one has.
func TestSnapshotSaysWhenTheLastBuildFinished(t *testing.T) {
	v := Open(t.TempDir())
	s, err := v.Snapshot()
	if err != nil || s.Build.FinishedAt != nil {
		t.Fatalf("before any build: %+v %v", s.Build, err)
	}
	last := ""
	if err := v.runPass(context.Background(), consentEmptyHistory{}, func() string { return "" }, &last); err != nil {
		t.Fatal(err)
	}
	if s, err = v.Snapshot(); err != nil || s.Build.FinishedAt == nil {
		t.Fatalf("after a build: %+v %v", s.Build, err)
	}
}
