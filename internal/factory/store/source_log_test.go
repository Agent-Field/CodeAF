package store

import (
	"testing"
	"time"
)

func TestSourceLogKeepsTheNewestAndCountsThisWeek(t *testing.T) {
	st := &Store{root: t.TempDir()}
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) // a Wednesday
	var m SourceMeta
	for i := 0; i < SourceLogMost+5; i++ {
		m.NoteRead(SourceRead{At: now.Add(-time.Duration(SourceLogMost+5-i) * time.Hour), OK: true, Found: 2, Filed: 1})
	}
	if len(m.Reads) != SourceLogMost || !m.Reads[len(m.Reads)-1].At.Equal(now.Add(-time.Hour)) {
		t.Fatalf("kept %d reads", len(m.Reads))
	}
	if err := st.SetSourceMeta("jira", m); err != nil {
		t.Fatal(err)
	}
	if err := st.NoteSourceWrite("jira", SourceWrite{At: now, Item: "ACME-1", OK: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.NoteSourceWrite("jira", SourceWrite{At: now.AddDate(0, 0, -7), Item: "ACME-0", OK: false}); err != nil {
		t.Fatal(err)
	}
	got, err := st.SourceMeta("jira")
	if err != nil || len(got.Reads) != SourceLogMost || len(got.Writes) != 2 {
		t.Fatalf("record = %+v (%v)", got, err)
	}
	week := got.Week(now)
	if week.Wrote != 1 || week.FailedWrite != 0 || week.Reads == 0 || week.Filed != week.Reads {
		t.Fatalf("week = %+v", week)
	}
}
