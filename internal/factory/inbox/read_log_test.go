package inbox

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A source's open detail lists its earlier reads: each pass of a feed keeps
// one line, newest first, saying when, whether the fetch worked, how many
// entries it fetched and how many new jobs it filed, and what a failure
// said. The log keeps the last store.MaxSourceReads passes and no more.
func TestEveryReadOfAFeedIsKeptNewestFirstAndBounded(t *testing.T) {
	st := openStore(t)
	f := &fakeFeed{name: "inbox:ops", entries: []Entry{entry()}}
	if _, err := PollOnce(context.Background(), f, st, "", func() time.Time { return at }); err != nil {
		t.Fatal(err)
	}
	// The same entry again files nothing new.
	if _, err := PollOnce(context.Background(), f, st, "", func() time.Time { return at.Add(time.Minute) }); err != nil {
		t.Fatal(err)
	}
	f.err, f.entries = errors.New("site down"), nil
	_, _ = PollOnce(context.Background(), f, st, "", func() time.Time { return at.Add(2 * time.Minute) })

	meta, _ := st.SourceMeta("inbox:ops")
	want := []store.SourceRead{
		{At: at.Add(2 * time.Minute), OK: false, Error: "site down"},
		{At: at.Add(time.Minute), OK: true, Fetched: 1},
		{At: at, OK: true, Fetched: 1, Filed: 1},
	}
	if len(meta.Reads) != len(want) {
		t.Fatalf("reads = %+v", meta.Reads)
	}
	for i, w := range want {
		got := meta.Reads[i]
		if !got.At.Equal(w.At) || got.OK != w.OK || got.Fetched != w.Fetched || got.Filed != w.Filed || got.Error != w.Error {
			t.Fatalf("read %d = %+v, want %+v", i, got, w)
		}
	}

	f.err = nil
	for i := range store.MaxSourceReads + 5 {
		_, _ = PollOnce(context.Background(), f, st, "", func() time.Time { return at.Add(time.Duration(10+i) * time.Minute) })
	}
	meta, _ = st.SourceMeta("inbox:ops")
	if len(meta.Reads) != store.MaxSourceReads || !meta.Reads[0].At.Equal(at.Add(time.Duration(10+store.MaxSourceReads+4)*time.Minute)) {
		t.Fatalf("bounded reads = %d, newest %v", len(meta.Reads), meta.Reads[0].At)
	}
}
