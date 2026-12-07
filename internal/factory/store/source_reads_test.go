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

func TestSourceMetaWeekRestartsOnMonday(t *testing.T) {
	sunday := time.Date(2026, 11, 29, 23, 0, 0, 0, time.UTC)
	m := SourceMeta{}.Logged(SourceRead{At: sunday, Count: 5})
	m = m.Logged(SourceRead{At: sunday.Add(2 * time.Hour), Count: 3})
	if m.WeekCount.Reads != 1 || m.WeekCount.Listed != 3 || !m.WeekCount.Start.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("week = %+v", m.WeekCount)
	}
	if w := m.WeekOf("jira", nil, sunday.Add(3*time.Hour)); w == nil || w.Reads != 1 || w.Jobs != 0 {
		t.Fatalf("WeekOf = %+v", w)
	}
}
