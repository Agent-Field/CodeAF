package main

// ── codeaf app: THE SETTINGS WINDOW (wave 8) ────────────────────────────────
//
// Every row the window draws is read from where it is kept and written back
// through that place's own door. The General rows and the pinned models are
// the app's (its state file); the model rows are the profile's crew rows (the
// checks run on the high tier and plans are made on the mastermind tier, the
// same rows `/crew` writes) and its fallback list; the always-allow rules are
// the profile's approval rows; memories are the memory store; the spending
// export is the usage ledger written out as CSV.

import (
	"encoding/csv"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/approval"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/store"
)

// appMemoryStore is the memory store, or an error where the process keeps
// none (memory off, or no engine in a test).
type appMemoryStore func() (*store.Store, error)

// settingsRow reads one profile row's value, and "" for a row this build lacks.
func settingsRow(profile, key string) string {
	row, ok := config.NewSettings(config.SettingsOptions{ProfileDir: profile}).Row(key)
	if !ok {
		return ""
	}
	return strings.TrimSpace(row.Value())
}

// applyRow writes one profile row, refusing what the row refuses.
func applyRow(profile, key, raw string) error {
	row, ok := config.NewSettings(config.SettingsOptions{ProfileDir: profile}).Row(key)
	if !ok {
		return appwire.Errorf(appwire.CodeEngine, "this build has no %s setting", key)
	}
	if err := row.Apply(raw); err != nil {
		return appwire.Errorf(appwire.CodeBadParams, "%s", err.Error())
	}
	return nil
}

// tierShown is a crew row as the window shows it: the model, or empty where
// the row follows the default or the router's pick.
func tierShown(value string) string {
	if value == config.CrewAuto {
		return ""
	}
	return value
}

// settingsExtra fills the wave 8 rows of settings.
func settingsExtra(settings *appwire.Settings, file appStateFile, profile string) {
	enabled, saved := config.MemorySettingAt(profile)
	source := "default"
	if saved {
		source = "saved"
	}
	settings.KnowledgeModel = config.KnowledgeModelRowAt(profile)
	on := config.RemoteControlAt(profile)
	settings.RemoteControl = &on
	triage := config.AfiMailTriageAt(profile)
	settings.AfiMailTriage = &triage
	rows := config.NewSettings(config.SettingsOptions{ProfileDir: profile})
	remoteRow, _ := rows.Row(config.KeyRemoteControl)
	triageRow, _ := rows.Row(config.KeyAfiMailTriage)
	settings.RemoteControlPinnedBy, _ = remoteRow.PinnedBy()
	settings.AfiMailTriagePinnedBy, _ = triageRow.PinnedBy()
	settings.Memory = appwire.MemorySettings{Enabled: enabled, Source: source, CostNote: config.MemoryCostNote}
	if account, err := user.Current(); err == nil {
		settings.You = settingsYou(account)
	}
	settings.Appearance, settings.TextSize = appwire.AppearanceSystem, appwire.TextMedium
	if file.Appearance != "" {
		settings.Appearance = file.Appearance
	}
	if file.TextSize != "" {
		settings.TextSize = file.TextSize
	}
	settings.OpenAtLogin = file.OpenAtLogin != nil && *file.OpenAtLogin
	settings.DockBadge = file.DockBadge == nil || *file.DockBadge
	settings.FollowFocus = file.FollowFocus == nil || *file.FollowFocus
	settings.PinnedModels = append([]string{}, file.PinnedModels...)
	settings.ChecksModel = tierShown(settingsRow(profile, config.KeyTierHighModel))
	settings.PlannerModel = tierShown(settingsRow(profile, config.KeyTierMastermindModel))
	if fallbacks := settingsRow(profile, config.KeyModelFallbacks); fallbacks != "" {
		first, _, _ := strings.Cut(fallbacks, ",")
		settings.FallbackModel = strings.TrimSpace(first)
	}
}

// applyExtra writes the wave 8 rows a patch names: the profile's rows first,
// because they can refuse, then the app's own.
func (b *appBackend) applyExtra(patch appwire.SettingsPatch, profile string) error {
	if patch.KnowledgeModel != nil {
		if err := applyRow(profile, config.KeyKnowledgeModel, *patch.KnowledgeModel); err != nil {
			return err
		}
	}
	if patch.MemoryEnabled != nil {
		if err := config.WriteMemoryEnabled(profile, *patch.MemoryEnabled); err != nil {
			return appEngineError(err)
		}
	}
	if patch.RemoteControl != nil {
		raw := "off"
		if *patch.RemoteControl {
			raw = "on"
		}
		if err := applyRow(profile, config.KeyRemoteControl, raw); err != nil {
			return err
		}
		if !*patch.RemoteControl {
			// OFF IS ABOUT PEOPLE AS WELL AS THE DOOR. The door already stops
			// handing chats out on its own (it reads the setting on every
			// ask), but another computer that is already looking at one of
			// these chats would go on looking, and typing, for as long as it
			// likes. So their views end now: what they typed is in the chat,
			// and they read it as the chat closing. ON needs no such step —
			// the next chat opened is offered, and the ones open stay as they
			// were.
			deskHost.endAllViewers()
		}
	}
	if patch.AfiMailTriage != nil {
		if err := applyRow(profile, config.KeyAfiMailTriage, strconv.FormatBool(*patch.AfiMailTriage)); err != nil {
			return err
		}
		b.afi.Load().Refresh()
	}
	for _, row := range []struct {
		key   string
		value *string
	}{
		{config.KeyTierHighModel, patch.ChecksModel},
		{config.KeyTierMastermindModel, patch.PlannerModel},
		{config.KeyModelFallbacks, patch.FallbackModel},
	} {
		if row.value == nil {
			continue
		}
		raw := *row.value
		if raw == "" && row.key != config.KeyModelFallbacks {
			raw = config.CrewAuto
		}
		if err := applyRow(profile, row.key, raw); err != nil {
			return err
		}
	}
	if patch.Appearance == nil && patch.TextSize == nil && patch.OpenAtLogin == nil && patch.DockBadge == nil && patch.FollowFocus == nil {
		return nil
	}
	err := b.state.write(func(f *appStateFile) error {
		if patch.Appearance != nil {
			f.Appearance = *patch.Appearance
		}
		if patch.TextSize != nil {
			f.TextSize = *patch.TextSize
		}
		if patch.OpenAtLogin != nil {
			v := *patch.OpenAtLogin
			f.OpenAtLogin = &v
		}
		if patch.DockBadge != nil {
			v := *patch.DockBadge
			f.DockBadge = &v
		}
		if patch.FollowFocus != nil {
			v := *patch.FollowFocus
			f.FollowFocus = &v
		}
		return nil
	})
	if err != nil {
		return appEngineError(err)
	}
	return nil
}

// PinModels keeps the models pinned to ⌥⌘1–5, in order.
func (b *appBackend) PinModels(ids []string) (appwire.Settings, error) {
	err := b.state.write(func(f *appStateFile) error {
		f.PinnedModels = append([]string(nil), ids...)
		return nil
	})
	if err != nil {
		return appwire.Settings{}, appEngineError(err)
	}
	settings, err := b.Settings()
	if err != nil {
		return appwire.Settings{}, err
	}
	b.emit.Emit(appwire.EventSettingsChanged, appwire.SettingsChanged{Settings: settings})
	return settings, nil
}

// Rules is every always-allow rule: each tool's standing answer, then the
// command patterns in the order they are matched.
func (b *appBackend) Rules() ([]appwire.Rule, error) {
	profile := config.ProfileDir()
	tools, bash, answered, err := config.SavedApprovalAnswers(profile)
	if err != nil {
		return nil, appEngineError(err)
	}
	at := func(key, name, action string) *time.Time {
		if when := answered(key, name, action); !when.IsZero() {
			return &when
		}
		return nil
	}
	var rules []appwire.Rule
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		rules = append(rules, appwire.Rule{ID: appwire.RuleTool + ":" + name, Kind: appwire.RuleTool, Tool: name, Action: tools[name], AnsweredAt: at(config.KeyToolApprovals, name, tools[name])})
	}
	for _, rule := range bash {
		rules = append(rules, appwire.Rule{ID: appwire.RuleBash + ":" + rule.Match, Kind: appwire.RuleBash, Tool: "bash", Match: rule.Match, Action: rule.Action, AnsweredAt: at(config.KeyBashApprovals, rule.Match, rule.Action)})
	}
	return rules, nil
}

// RemoveRule takes one rule out of its row, leaving the rest as written.
func (b *appBackend) RemoveRule(id string) error {
	profile := config.ProfileDir()
	kind, name, ok := strings.Cut(id, ":")
	if !ok || name == "" {
		return appwire.Errorf(appwire.CodeBadParams, "%s is not a rule id", id)
	}
	switch kind {
	case appwire.RuleTool:
		tools, err := config.ParseToolApprovals(config.ToolApprovalsAt(profile))
		if err != nil {
			return appEngineError(err)
		}
		if _, held := tools[name]; !held {
			return appwire.Errorf(appwire.CodeNotFound, "there is no rule for %s", name)
		}
		delete(tools, name)
		names := make([]string, 0, len(tools))
		for n := range tools {
			names = append(names, n)
		}
		sort.Strings(names)
		pairs := make([]string, 0, len(names))
		for _, n := range names {
			pairs = append(pairs, n+":"+tools[n])
		}
		return applyRow(profile, config.KeyToolApprovals, strings.Join(pairs, ", "))
	case appwire.RuleBash:
		rules, err := config.ParseBashApprovals(config.BashApprovalsAt(profile))
		if err != nil {
			return appEngineError(err)
		}
		kept := rules[:0]
		found := false
		for _, rule := range rules {
			if rule.Match == name && !found {
				found = true
				continue
			}
			kept = append(kept, rule)
		}
		if !found {
			return appwire.Errorf(appwire.CodeNotFound, "there is no rule for %s", name)
		}
		return applyRow(profile, config.KeyBashApprovals, config.FormatBashApprovals(kept))
	}
	return appwire.Errorf(appwire.CodeBadParams, "%s is not a rule id", id)
}

// Memories is what codeaf remembers, newest first.
func (b *appBackend) Memories(limit int) ([]appwire.Memory, error) {
	brain, err := b.memoryOf()
	if err != nil {
		return nil, err
	}
	rows, err := brain.ListMemories(nil, limit)
	if err != nil {
		return nil, appEngineError(err)
	}
	out := make([]appwire.Memory, 0, len(rows))
	for _, m := range rows {
		out = append(out, appMemory(m))
	}
	return out, nil
}

func appMemory(m store.Memory) appwire.Memory {
	out := appwire.Memory{ID: m.ID, Title: m.Title, Text: m.Text, Owner: m.Owner, Project: m.ProjectName, Origin: m.Origin}
	if m.IsManualNote() {
		out.Rev = m.UpdatedSeq
	}
	return out
}

func allowManualMemoryWrite() error {
	policy, err := v3Policy("", config.ProfileDir(), false)
	if err != nil {
		return appEngineError(err)
	}
	if policy.Check("remember", nil).Action != approval.ActionAllow {
		return appwire.Errorf(appwire.CodeForbidden, "the profile's remember permission does not allow saving directly from Settings")
	}
	return nil
}

// RememberMemory keeps a Settings note in the local profile's memory.
func (b *appBackend) RememberMemory(text string) (appwire.Memory, error) {
	if err := allowManualMemoryWrite(); err != nil {
		return appwire.Memory{}, err
	}
	brain, err := b.memoryOf()
	if err != nil {
		return appwire.Memory{}, err
	}
	note, err := session.RememberPersonalNote(brain, text)
	if err != nil {
		return appwire.Memory{}, appManualNoteError(err)
	}
	b.chats.wakePublication()
	return appMemory(note), nil
}

// EditMemoryNote changes a personal Settings note at its last read revision.
func (b *appBackend) EditMemoryNote(id, text string, rev int64) (int64, error) {
	if err := allowManualMemoryWrite(); err != nil {
		return 0, err
	}
	brain, err := b.memoryOf()
	if err != nil {
		return 0, err
	}
	saved, err := brain.UpdateManualMemoryNote(id, text, rev)
	if err != nil {
		return 0, appManualNoteError(err)
	}
	b.chats.wakePublication()
	return saved, nil
}

// ForgetMemoryNote forgets a personal Settings note at its last read revision.
func (b *appBackend) ForgetMemoryNote(id string, rev int64) error {
	brain, err := b.memoryOf()
	if err != nil {
		return err
	}
	if err := brain.ForgetManualMemoryNote(id, rev); err != nil {
		return appManualNoteError(err)
	}
	b.chats.wakePublication()
	return nil
}

func appManualNoteError(err error) error {
	switch {
	case errors.Is(err, store.ErrManualNoteStale):
		return appwire.Errorf(appwire.CodeStale, "%s", err.Error())
	case errors.Is(err, store.ErrManualNoteMissing):
		return appwire.Errorf(appwire.CodeNotFound, "%s", err.Error())
	case errors.Is(err, store.ErrInvalid):
		return appwire.Errorf(appwire.CodeBadParams, "%s", err.Error())
	default:
		return appEngineError(err)
	}
}

// ForgetMemory forgets one memory.
func (b *appBackend) ForgetMemory(id string) error {
	brain, err := b.memoryOf()
	if err != nil {
		return err
	}
	if err := brain.ForgetMemory(id); err != nil {
		return appEngineError(err)
	}
	b.chats.wakePublication()
	return nil
}

// memoryOf is the memory store, or the refusal that says there is none.
func (b *appBackend) memoryOf() (*store.Store, error) {
	if b.memoryStore == nil {
		return nil, appwire.Errorf(appwire.CodeEngine, "saved memory can't be read: this engine has no saved memory store")
	}
	brain, err := b.memoryStore()
	if appMissingKey(err) {
		return nil, appwire.Errorf(appwire.CodeEngine, "saved memory can't be read without a model key: add one in Settings › Accounts › Providers")
	}
	if err != nil {
		return nil, appwire.Errorf(appwire.CodeEngine, "saved memory can't be read: %v", err)
	}
	if brain == nil {
		return nil, appwire.Errorf(appwire.CodeEngine, "saved memory can't be read: this engine has no saved memory store")
	}
	return brain, nil
}

// ExportSpend writes every call billed in [from, to) as CSV into the app's
// exports folder, and answers the file's path.
func (b *appBackend) ExportSpend(from, to time.Time) (string, error) {
	lines, err := session.ReadUsage(session.UsageLedgerPath(), from)
	if err != nil {
		return "", appEngineError(err)
	}
	dir := filepath.Join(home.Dir(), appStateFolder, "exports")
	if err := os.MkdirAll(dir, appStateFolderMode); err != nil {
		return "", appEngineError(err)
	}
	path := filepath.Join(dir, "spending-"+from.Format("2006-01-02")+"-to-"+to.AddDate(0, 0, -1).Format("2006-01-02")+".csv")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, appStateFileMode)
	if err != nil {
		return "", appEngineError(err)
	}
	w := csv.NewWriter(file)
	_ = w.Write([]string{"at", "day", "conversation", "model", "role", "seat", "calls", "input_tokens", "output_tokens", "usd"})
	for _, line := range lines {
		if line.Kind == executor.UnbilledMarkerKind || !line.At.Before(to) || line.At.Before(from) {
			continue
		}
		_ = w.Write([]string{
			line.At.Format(time.RFC3339), line.Day, line.Session, line.Model, line.Role, string(line.Seat),
			strconv.Itoa(line.Calls), strconv.Itoa(line.Input), strconv.Itoa(line.Output), strconv.FormatFloat(line.USD, 'f', -1, 64),
		})
	}
	w.Flush()
	if err := errors.Join(w.Error(), file.Close()); err != nil {
		return "", appEngineError(err)
	}
	return path, nil
}

// MemorySettings advertises the live memory switch on the app wire.
func (b *appBackend) MemorySettings() {}

// RemoteControlSettings makes the hello announce settings.remote_control: the
// desktop engine always serves the row, off or on, so the window can show the
// switch before anything is turned on.
func (b *appBackend) RemoteControlSettings() {}

// AfiMailTriageSettings advertises the switch even when the host is disabled.
func (b *appBackend) AfiMailTriageSettings() {}

// YouSettings marks settings.get's `you` (appwire.FeatureSettingsYou).
func (b *appBackend) YouSettings() {}

// settingsYou is the computer account's full name, else its login.
func settingsYou(account *user.User) *appwire.SettingsYou {
	if account == nil {
		return nil
	}
	name, _, _ := strings.Cut(account.Name, ",") // GECOS keeps extra fields after a comma
	if name = strings.TrimSpace(name); name != "" {
		return &appwire.SettingsYou{Name: name, Source: "account_name"}
	}
	if login := strings.TrimSpace(account.Username); login != "" {
		if _, after, ok := strings.Cut(login, `\`); ok {
			login = after
		}
		return &appwire.SettingsYou{Name: login, Source: "login"}
	}
	return nil
}

// settingsRowFree is nil when a write to the row would take effect, and the
// engine's own refusal when the environment pins it. It is
// asked before any other field of a patch lands, so a pinned row refuses the
// patch whole instead of half applying it (the day limit does the same).
func settingsRowFree(profile, key string) error {
	row, ok := config.NewSettings(config.SettingsOptions{ProfileDir: profile}).Row(key)
	if !ok {
		return appwire.Errorf(appwire.CodeEngine, "this build has no %s setting", key)
	}
	if name, pinned := row.PinnedBy(); pinned {
		return appwire.Errorf(appwire.CodeBadParams, "%s is set by %s", row.Label, name)
	}
	return nil
}

func (b *appBackend) RevokePhoneStanding(id string, at time.Time) error {
	kind, name, ok := strings.Cut(id, ":")
	if !ok || name == "" {
		return appwire.Errorf(appwire.CodeBadParams, "invalid rule ID")
	}
	var key string
	switch kind {
	case appwire.RuleTool:
		key = config.KeyToolApprovals
	case appwire.RuleBash:
		key = config.KeyBashApprovals
	default:
		return appwire.Errorf(appwire.CodeBadParams, "invalid rule kind")
	}
	removed, err := config.RevokeSavedApproval(config.ProfileDir(), key, name, at)
	if err != nil {
		return appEngineError(err)
	}
	if !removed {
		return appwire.Errorf(appwire.CodeConflict, "that saved allow changed")
	}
	return nil
}
