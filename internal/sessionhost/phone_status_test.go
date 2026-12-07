//go:build linux

package sessionhost

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPhoneListShowsOnlyFreshQuestionsFromTheChatsLiveProcess(t *testing.T) {
	cfg := testConfig(t)
	s, _, procs := testSupervisor(t, cfg, healthyReport())
	createChat(t, s, "alice", chatA)
	uid := s.registry.sessions[chatA].UID
	procs.live[uid] = []int{1234}

	dir := filepath.Join(cfg.Data, "phone", chatA)
	if err := os.MkdirAll(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "question.json")
	write := func(pid int, updated time.Time) {
		t.Helper()
		raw := fmt.Sprintf(`{"id":7,"title":"Cedar or birch?","at":%q,"pid":%d,"updated_at":%q}`,
			updated.UTC().Format(time.RFC3339Nano), pid, updated.UTC().Format(time.RFC3339Nano))
		if err := os.WriteFile(file, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exposed := func(person, query string) bool {
		t.Helper()
		w := request(s, "GET", "/v1/sessions"+query, cfg.Secret, person, "")
		var list struct {
			Sessions []struct {
				Question json.RawMessage `json:"phone_question"`
			}
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		return len(list.Sessions) == 1 && len(list.Sessions[0].Question) > 0
	}

	write(1234, time.Now())
	if !exposed("alice", "?phone=1") {
		t.Error("the live question is missing from the owner's phone listing")
	}
	if exposed("alice", "") || exposed("bob", "?phone=1") {
		t.Error("the question escaped the owner's phone listing")
	}
	write(1234, time.Now().Add(-time.Minute))
	if exposed("alice", "?phone=1") {
		t.Error("an expired question was listed")
	}
	write(5678, time.Now())
	if exposed("alice", "?phone=1") {
		t.Error("a question from a dead process was listed")
	}
}

func TestHostedListingKeepsATitlePublishedWithNoWindow(t *testing.T) {
	cfg := testConfig(t)
	s, _, _ := testSupervisor(t, cfg, healthyReport())
	createChat(t, s, "alice", chatA)
	dir := filepath.Join(cfg.Data, "phone", chatA)
	if err := os.MkdirAll(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "title"), []byte("Choose the wood\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := request(s, "GET", "/v1/sessions", cfg.Secret, "alice", "")
	var list struct{ Sessions []chatStatus }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Sessions) != 1 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if got := list.Sessions[0]; got.Title != "Choose the wood" || got.State != "suspended" {
		t.Errorf("suspended chat listed with title %q and state %q", got.Title, got.State)
	}
}
