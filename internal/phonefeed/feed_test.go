package phonefeed

import (
	"testing"
	"time"
)

func TestPhoneFeedPagesAndReportsRemovalAndRevision(t *testing.T) {
	var feed Feed
	now := time.Now()
	beforeUSD, afterUSD := 1.0, 2.0
	first := []Row{
		{ID: "ask:a", Kind: "decision", State: "waiting", Revision: "a"},
		{ID: "ask:b", Kind: "decision", State: "later", Revision: "b"},
		{ID: "spend", Kind: "spend", Revision: "1", USD: &beforeUSD},
	}
	page, err := feed.Read("me", "needs", Params{Limit: 1}, first, now)
	if err != nil || len(page.Rows) != 1 || page.Rows[0].ID != "ask:a" || page.Counts["later"] != 1 || page.Next == "" {
		t.Fatalf("first page %+v, %v", page, err)
	}
	second, err := feed.Read("me", "needs", Params{Cursor: page.Next, Limit: 1}, first, now)
	if err != nil || len(second.Rows) != 1 || second.Rows[0].ID != "ask:b" || second.Next != "" || second.Cursor != page.Cursor {
		t.Fatalf("second page %+v, %v", second, err)
	}
	updated := []Row{
		{ID: "ask:b", Kind: "decision", State: "waiting", Revision: "b2"},
		{ID: "spend", Kind: "spend", Revision: "2", USD: &afterUSD},
	}
	p, err := feed.Read("me", "changes", Params{Cursor: page.Cursor, Limit: 2}, updated, now)
	if err != nil || len(p.Events) != 2 || p.Events[0].Kind != "removed" || p.Events[0].ID != "ask:a" || p.Events[1].Row.Revision != "b2" || p.Next == "" {
		t.Fatalf("delta %+v, %v", p, err)
	}
	q, err := feed.Read("me", "changes", Params{Cursor: p.Next, Limit: 2}, updated, now)
	if err != nil || len(q.Events) != 1 || q.Events[0].Kind != "spend" || q.Events[0].DeltaUSD == nil || *q.Events[0].DeltaUSD != 1 || q.Next != "" || q.Cursor == page.Cursor {
		t.Fatalf("delta page %+v, %v", q, err)
	}
	if _, err := feed.Read("someone else", "changes", Params{Cursor: page.Cursor}, updated, now); err != ErrCursor {
		t.Fatalf("cross-view cursor: %v", err)
	}
}

func TestPhoneFeedRetainsBaselineAcrossPageAllocationAtCapacity(t *testing.T) {
	var feed Feed
	now := time.Now()
	baseline, err := feed.Read("caller", "needs", Params{}, []Row{{ID: "a", Kind: "decision", State: "waiting"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < maxCursors; i++ {
		_, err := feed.Read("another", "needs", Params{}, []Row{{ID: "a", At: now.Add(time.Duration(i))}}, now.Add(time.Duration(i)))
		if err != nil {
			t.Fatal(err)
		}
	}
	rows := []Row{{ID: "b", Kind: "decision", State: "waiting"}}
	page, err := feed.Read("caller", "changes", Params{Cursor: baseline.Cursor, Limit: 1}, rows, now.Add(time.Second))
	if err != nil || len(page.Events) != 1 || page.Events[0].ID != "a" || page.Events[0].Kind != "removed" || page.Next == "" {
		t.Fatalf("delta lost its baseline: %+v, %v", page, err)
	}
	last, err := feed.Read("caller", "changes", Params{Cursor: page.Next, Limit: 1}, rows, now.Add(time.Second))
	if err != nil || len(last.Events) != 1 || last.Events[0].ID != "b" {
		t.Fatalf("delta could not resume: %+v, %v", last, err)
	}
}
