package serve_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

func TestPhoneOrgFeedReportsVisibleNeedsAndRemoval(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	it, err := st.Create(factory.Item{Title: "Review this", Repo: "owner/repo", State: factory.StateNeedsYou, Question: "Which file?", QKind: "step", Changed: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	h := serve.New(factory.Seam{
		Load:   func() (factory.Snapshot, error) { items, err := st.List(); return factory.Snapshot{Items: items}, err },
		GitHub: func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: "mei"}, nil },
	}, config)
	t.Cleanup(h.Close)
	read := func(path string) phonefeed.Page {
		t.Helper()
		w := verbRequest(h, http.MethodGet, path, "")
		var page phonefeed.Page
		if err := json.Unmarshal(w.Body.Bytes(), &page); w.Code != 200 || err != nil {
			t.Fatalf("%d %s %v", w.Code, w.Body, err)
		}
		return page
	}
	before := read("/v1/phone/needs?limit=1")
	if len(before.Rows) != 1 || before.Rows[0].ID != fmt.Sprintf("job:%d:decision", it.ID) || before.Counts["waiting"] != 1 {
		t.Fatalf("%+v", before)
	}
	if err := st.Update(it.ID, func(i *factory.Item) error { i.State = factory.StateShipped; i.Question = ""; i.QKind = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	changes := read("/v1/phone/changes?cursor=" + before.Cursor)
	if len(changes.Events) != 2 || changes.Events[0].Kind != "finished" || changes.Events[1].Kind != "removed" {
		t.Fatalf("%+v", changes)
	}
}
