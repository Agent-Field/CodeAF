package serve_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/phoneaside"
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
	post := func(path string, body any, out any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		w := verbRequest(h, http.MethodPost, path, string(raw))
		if err := json.Unmarshal(w.Body.Bytes(), out); w.Code != 200 || err != nil {
			t.Fatalf("%s: %d %s %v", path, w.Code, w.Body, err)
		}
	}
	var quote phoneaside.Quote
	post("/v1/phone/aside/quote", phoneaside.Ask{Anchor: phoneaside.Anchor{ID: row.ID, Revision: row.Revision}, Question: "What led here?"}, &quote)
	var thread phoneops.Result
	post("/v1/phone/aside", phoneaside.Commit{Key: "aside-one", Token: quote.Token}, &thread)
	if thread.Aside == nil || !strings.Contains(thread.Aside.Answer, "Which file?") || answered != 0 {
		t.Fatalf("private aside before action: %+v, answered=%d", thread, answered)
	}
	b := phoneops.Batch{Key: "one", NotAfter: now.Add(time.Minute).UnixMilli(), Items: []phoneops.Decision{{ID: row.ID, Revision: row.Revision, Action: "answer", Text: "left", AsideID: "aside-one"}}}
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
	if out := send(b); out.State != "accepted" || out.AsideID != "aside-one" {
		t.Fatalf("first %+v", out)
	}
	if out := send(b); out.State != "accepted" || answered != 1 {
		t.Fatalf("replay %+v calls=%d", out, answered)
	}
	b.Key = "two"
	if out := send(b); out.State != "stale" || out.Winner == nil || out.Winner.Actor != "mei" || out.Winner.ActorID != "mei" || answered != 1 {
		t.Fatalf("stale %+v calls=%d", out, answered)
	}
}

func TestPhoneSendBackQueuesRevisablePlanWithNote(t *testing.T) {
	f := newV2Jobs(t)
	plan := f.create(t, revisablePlan("sam", false))
	w := verbRequest(f.h, http.MethodGet, "/v1/phone/needs", "")
	var page phonefeed.Page
	if err := json.Unmarshal(w.Body.Bytes(), &page); w.Code != 200 || err != nil || len(page.Rows) != 1 {
		t.Fatalf("needs %d %s (%v)", w.Code, w.Body, err)
	}
	row := page.Rows[0]
	const note = "Add regression coverage."
	batch := phoneops.Batch{
		Key: "send-back", NotAfter: time.Unix(0, f.clock.Load()).Add(time.Minute).UnixMilli(),
		Items: []phoneops.Decision{{ID: row.ID, Revision: row.Revision, Action: "reject_plan", Text: note}},
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	w = verbRequest(f.h, http.MethodPost, "/v1/phone/decide", string(raw))
	var result phoneops.Result
	if err := json.Unmarshal(w.Body.Bytes(), &result); w.Code != 200 || err != nil ||
		len(result.Items) != 1 || result.Items[0].ID != row.ID || result.Items[0].State != "accepted" {
		t.Fatalf("send back %d %s (%v)", w.Code, w.Body, err)
	}
	got, err := f.st.Get(plan.ID)
	if err != nil || got.State != factory.StateQueued || strings.Join(got.Notes, "|") != note {
		t.Fatalf("sent-back plan: state=%s notes=%q err=%v", got.State, got.Notes, err)
	}
}
