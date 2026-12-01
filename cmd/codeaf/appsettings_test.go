package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/store"
)

// settingsBackend is a backend over a profile and a home of its own.
func settingsBackend(t *testing.T) *appBackend {
	t.Helper()
	t.Setenv(config.ProfileDirEnv, t.TempDir())
	t.Setenv(home.EnvVar, t.TempDir())
	backend := newFakeBackend(newAppRecorder(), nil)
	t.Cleanup(func() { backend.Close() })
	backend.state = &appState{path: filepath.Join(t.TempDir(), appStateName)}
	return backend
}

// THE GENERAL ROWS READ THEIR DEFAULTS UNTIL SET, and a set row reads back.
func TestAppSettingsGeneralRowsAndPins(t *testing.T) {
	backend := settingsBackend(t)
	got, err := backend.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if got.Appearance != appwire.AppearanceSystem || got.TextSize != appwire.TextMedium || got.OpenAtLogin || !got.DockBadge || got.PinnedModels == nil {
		t.Fatalf("the defaults = %+v", got)
	}
	dark, off := appwire.AppearanceDark, false
	got, err = backend.SetSettings(appwire.SettingsPatch{Appearance: &dark, DockBadge: &off})
	if err != nil || got.Appearance != dark || got.DockBadge {
		t.Fatalf("after the set = %+v, %v", got, err)
	}
	got, err = backend.PinModels([]string{"deepseek/deepseek-v4", "qwen/qwen3.5"})
	if err != nil || len(got.PinnedModels) != 2 || got.PinnedModels[1] != "qwen/qwen3.5" {
		t.Fatalf("pinned = %+v, %v", got.PinnedModels, err)
	}
}

// AN ALWAYS-ALLOW RULE IS LISTED AND REMOVED FROM ITS OWN ROW, leaving the
// others as they were.
func TestAppRulesListAndRemove(t *testing.T) {
	backend := settingsBackend(t)
	profile := config.ProfileDir()
	if err := config.RememberToolApproval(profile, "read", "allow"); err != nil {
		t.Fatal(err)
	}
	if err := config.RememberBashApproval(profile, "git status*"); err != nil {
		t.Fatal(err)
	}
	rules, err := backend.Rules()
	if err != nil || len(rules) != 2 {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	if err := backend.RemoveRule("bash:git status*"); err != nil {
		t.Fatal(err)
	}
	rules, _ = backend.Rules()
	if len(rules) != 1 || rules[0].ID != "tool:read" {
		t.Fatalf("after the removal = %+v", rules)
	}
	var wire *appwire.Error
	if err := backend.RemoveRule("tool:write"); err == nil || !errors.As(err, &wire) || wire.Code != appwire.CodeNotFound {
		t.Fatalf("removing a rule nobody wrote = %v", err)
	}
}

// THE SPENDING EXPORT IS THE LEDGER'S CALLS IN THE RANGE, as CSV.
func TestAppSpendExportWritesTheRange(t *testing.T) {
	backend := settingsBackend(t)
	day := time.Date(2026, 10, 14, 12, 0, 0, 0, time.Local)
	path := session.UsageLedgerPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, line := range []session.UsageLine{
		{At: day, Day: "2026-10-14", Model: "deepseek/deepseek-v4", Calls: 1, USD: 0.25},
		{At: day.AddDate(0, 0, 3), Day: "2026-10-17", Model: "qwen/qwen3.5", Calls: 1, USD: 1},
	} {
		raw, _ := json.Marshal(line)
		b.Write(raw)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 10, 14, 0, 0, 0, 0, time.Local)
	out, err := backend.ExportSpend(from, from.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "deepseek/deepseek-v4") || strings.Contains(text, "qwen/qwen3.5") || !strings.HasPrefix(text, "at,day,") {
		t.Fatalf("the export:\n%s", text)
	}
}

func TestAppRulesReportOnlyStoredAnswerTimes(t *testing.T) {
	b := settingsBackend(t)
	profile := config.ProfileDir()
	if err := applyRow(profile, config.KeyToolApprovals, "read:allow"); err != nil {
		t.Fatal(err)
	}
	if err := config.RememberToolApproval(profile, "read", "allow"); err != nil {
		t.Fatal(err)
	}
	if err := config.RememberBashApproval(profile, "git status*"); err != nil {
		t.Fatal(err)
	}
	rules, err := b.Rules()
	if err != nil || len(rules) != 2 {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	legacy, _ := json.Marshal(rules[0])
	saved, _ := json.Marshal(rules[1])
	if strings.Contains(string(legacy), "answered_at") || !strings.Contains(string(saved), "answered_at") {
		t.Fatalf("legacy = %s, saved = %s", legacy, saved)
	}
	if err := b.RemoveRule("bash:git status*"); err != nil {
		t.Fatal(err)
	}
	if err := applyRow(profile, config.KeyBashApprovals, "deny git status*"); err != nil {
		t.Fatal(err)
	}
	rules, err = b.Rules()
	if err != nil || len(rules) != 2 {
		t.Fatalf("rules after edit = %+v, %v", rules, err)
	}
	edited, _ := json.Marshal(rules[1])
	if strings.Contains(string(edited), "answered_at") {
		t.Fatalf("another answer inherited the prior time: %s", edited)
	}
}

func TestSettingsRememberSavesPersonalNoteWithoutAChat(t *testing.T) {
	b := settingsBackend(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "memories.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b.memoryStore = func() (*store.Store, error) { return db, nil }
	w := wireOver(t, b)
	var first, again appwire.Memory
	params := map[string]any{"text": "The release notes go out on Fridays."}
	w.must("memory.remember", params, &first)
	w.must("memory.remember", params, &again)
	if first.ID == "" || first.ID != again.ID || first.Owner != store.OwnerUser || first.Origin != store.OriginPerson {
		t.Fatalf("first = %+v, second = %+v", first, again)
	}
	var listed appwire.MemoriesResult
	w.must("memory.list", map[string]any{}, &listed)
	if len(listed.Memories) != 1 || listed.Memories[0].Text != params["text"] {
		t.Fatalf("memories = %+v", listed)
	}
	if err := config.RememberToolApproval(config.ProfileDir(), "remember", "deny"); err != nil {
		t.Fatal(err)
	}
	w.mustFail("memory.remember", map[string]any{"text": "This note is blocked."}, appwire.CodeForbidden)
	w.must("memory.list", map[string]any{}, &listed)
	if len(listed.Memories) != 1 {
		t.Fatalf("refused note reached the memory store: %+v", listed)
	}
}

func TestSettingsManualNoteEditsAndForgetRequireTheReadRevision(t *testing.T) {
	b := settingsBackend(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b.memoryStore = func() (*store.Store, error) { return db, nil }
	w := wireOver(t, b)
	var first struct {
		ID  string `json:"id"`
		Rev int64  `json:"rev"`
	}
	w.must("memory.remember", map[string]any{"text": "Release on Fridays."}, &first)
	var edit struct {
		Rev int64 `json:"rev"`
	}
	change := map[string]any{"id": first.ID, "rev": first.Rev, "text": "Release on Thursdays."}
	w.mustFail("memory.note_edit", map[string]any{"id": first.ID, "text": change["text"]}, appwire.CodeBadParams)
	w.must("memory.note_edit", change, &edit)
	if first.Rev <= 0 || edit.Rev <= first.Rev {
		t.Fatalf("memory revision did not increase: %d to %d", first.Rev, edit.Rev)
	}
	w.mustFail("memory.note_edit", change, appwire.CodeStale)
	w.mustFail("memory.note_forget", map[string]any{"id": first.ID, "rev": first.Rev}, appwire.CodeStale)
	var memory appwire.MemoriesResult
	w.must("memory.list", map[string]any{}, &memory)
	if len(memory.Memories) != 1 || memory.Memories[0].Text != change["text"] {
		t.Fatalf("stale writes changed the note: %+v", memory)
	}
	w.must("memory.note_forget", map[string]any{"id": first.ID, "rev": edit.Rev}, nil)
	w.must("memory.list", map[string]any{}, &memory)
	if len(memory.Memories) != 0 {
		t.Fatalf("forgotten note still listed: %+v", memory)
	}
	learned, err := db.AddMemory(store.Memory{Owner: store.OwnerUser, Origin: store.OriginModel, Type: store.MemoryFact, Text: "Billing is reconciled each week."})
	if err != nil {
		t.Fatal(err)
	}
	w.mustFail("memory.note_forget", map[string]any{"id": learned.ID, "rev": learned.UpdatedSeq}, appwire.CodeNotFound)
}
