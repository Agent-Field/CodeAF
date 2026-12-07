package inbox

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A source's detail lists the items it refused before they became jobs
// (Design 2 F06): each keeps its title, its id at the source, why it was
// refused and when, newest first and bounded. An entry that was filed is not
// listed.
func TestEveryRefusedEntryIsKeptNewestFirstAndBounded(t *testing.T) {
	st := openStore(t)
	bad := entry()
	bad.ExternalID, bad.Title, bad.Priority = "OPS-9", "Restart stuck export workers", "whenever"
	f := &fakeFeed{name: "inbox:ops", entries: []Entry{entry(), bad}}
	if _, err := PollOnce(context.Background(), f, st, "", func() time.Time { return at }); err == nil {
		t.Fatal("a refused entry did not fail the pass")
	}
	meta, _ := st.SourceMeta("inbox:ops")
	if len(meta.Refused) != 1 {
		t.Fatalf("refused = %+v, want the one refused entry", meta.Refused)
	}
	got := meta.Refused[0]
	if got.ID != "OPS-9" || got.Title != "Restart stuck export workers" || !got.At.Equal(at) || !strings.Contains(got.Why, "priority") {
		t.Fatalf("refused = %+v", got)
	}
	// The same entry refused again is listed once, at its latest refusal.
	f.entries = []Entry{bad}
	_, _ = PollOnce(context.Background(), f, st, "", func() time.Time { return at.Add(time.Minute) })
	meta, _ = st.SourceMeta("inbox:ops")
	if len(meta.Refused) != 1 || !meta.Refused[0].At.Equal(at.Add(time.Minute)) {
		t.Fatalf("refused again = %+v, want one line at its latest refusal", meta.Refused)
	}
	for i := range store.MaxSourceRefused + 3 {
		other := bad
		other.ExternalID = "OPS-" + strconv.Itoa(100+i)
		f.entries = []Entry{other}
		_, _ = PollOnce(context.Background(), f, st, "", func() time.Time { return at.Add(time.Duration(2+i) * time.Minute) })
	}
	meta, _ = st.SourceMeta("inbox:ops")
	if len(meta.Refused) != store.MaxSourceRefused || !meta.Refused[0].At.Equal(at.Add(time.Duration(store.MaxSourceRefused+4)*time.Minute)) {
		t.Fatalf("bounded refused = %d, newest %v", len(meta.Refused), meta.Refused[0].At)
	}
}
