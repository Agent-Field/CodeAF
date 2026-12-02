package store

import (
	"testing"
	"time"
)

func TestSourceMetaLoggedKeepsTheNewestReadsFirst(t *testing.T) {
	var m SourceMeta
	at := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
	for i := range SourceReadsKept + 3 {
		m = m.Logged(SourceRead{At: at.Add(time.Duration(i) * time.Minute), Count: i})
	}
	if len(m.Reads) != SourceReadsKept || m.Reads[0].Count != SourceReadsKept+2 {
		t.Fatalf("reads = %d, newest = %+v", len(m.Reads), m.Reads[0])
	}
}
