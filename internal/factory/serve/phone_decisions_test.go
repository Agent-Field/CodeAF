package serve_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
)

func TestPhoneOrgDecisionUsesCheckedVerbAndDoesNotRepeat(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	it, err := st.Create(factory.Item{Title: "Review this", Repo: "owner/repo", State: factory.StateNeedsYou, Question: "Which file?", QKind: "step", Changed: now})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config
	cfg.Store = st
	answered := 0
	h := serve.New(factory.Seam{
		Load:   func() (factory.Snapshot, error) { items, err := st.List(); return factory.Snapshot{Items: items}, err },
		GitHub: func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: "mei"}, nil },
		Answer: func(id int, yes bool, words string) error {
			answered++
			if id != it.ID || yes || words != "left" {
				t.Fatalf("checked answer %d %t %s", id, yes, words)
			}
			return st.Update(id, func(cur *factory.Item) error {
				cur.State, cur.Question, cur.QKind = factory.StateShipped, "", ""
				cur.AnsweredQuestions = []factory.Question{{Answer: &factory.Answer{By: "mei", At: now, Text: words}}}
				return nil
			})
		},
	}, cfg)
	t.Cleanup(h.Close)
	w := verbRequest(h, http.MethodGet, "/v1/phone/needs", "")
	var needs phonefeed.Page
	if err := json.Unmarshal(w.Body.Bytes(), &needs); err != nil || len(needs.Rows) != 1 {
		t.Fatalf("needs %d %s %v", w.Code, w.Body, err)
	}
	row := needs.Rows[0]
	b := phoneops.Batch{Key: "one", NotAfter: now.Add(time.Minute).UnixMilli(), Items: []phoneops.Decision{{ID: row.ID, Revision: row.Revision, Action: "answer", Text: "left"}}}
	send := func(b phoneops.Batch) phoneops.Result {
		t.Helper()
		raw, _ := json.Marshal(b)
		w := verbRequest(h, http.MethodPost, "/v1/phone/decide", string(raw))
		var out phoneops.Result
		if err := json.Unmarshal(w.Body.Bytes(), &out); w.Code != 200 || err != nil || len(out.Items) != 1 {
			t.Fatalf("decide %d %s %v", w.Code, w.Body, err)
		}
		return out.Items[0]
	}
	if out := send(b); out.State != "accepted" {
		t.Fatalf("first %+v", out)
	}
	if out := send(b); out.State != "accepted" || answered != 1 {
		t.Fatalf("replay %+v calls=%d", out, answered)
	}
	b.Key = "two"
	if out := send(b); out.State != "stale" || out.Winner == nil || out.Winner.Actor != "mei" || answered != 1 {
		t.Fatalf("stale %+v calls=%d", out, answered)
	}
}
