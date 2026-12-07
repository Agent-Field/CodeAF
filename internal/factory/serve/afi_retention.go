package serve

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// Retention policy metadata stays private to the settings store. A cutoff
// retained across policy changes keeps expired history from becoming visible
// again, including when the conversation is first read after the change.
type afiPreferenceRecord struct {
	api.AfiPreferencesSet
	ExpiryFloor *time.Time `json:"retention_expiry_floor,omitempty"`
	ModelEpoch  int        `json:"retention_model_epoch,omitempty"`
}

type afiPreferenceState struct {
	afiPreferenceRecord
	Rev int
}

func (h *Handler) readAfiPreferenceState(ws, person string) (afiPreferenceState, error) {
	var state afiPreferenceState
	rev, err := h.config.Store.AfiSetting(ws, person, afiPreferences, &state.afiPreferenceRecord)
	state.Rev = rev
	return state, err
}

func (h *Handler) saveAfiPreferences(ws, person string, rev int, body api.AfiPreferencesSet) error {
	old, err := h.readAfiPreferenceState(ws, person)
	if err != nil {
		return err
	}
	if old.Rev != rev {
		return store.ErrAfiSettingStale
	}

	now := h.clock().UTC()
	current := old.afiPreferenceRecord
	floor := current.expireBefore(now)
	if old.RetentionDays > 0 || body.RetentionDays > 0 {
		current.ModelEpoch = rev + 1
	}
	current.AfiPreferencesSet = body
	if next := current.expireBefore(now); next.After(floor) {
		floor = next
	}
	if !floor.IsZero() {
		current.ExpiryFloor = &floor
	}
	return h.config.Store.SetAfiSetting(ws, person, afiPreferences, rev, current, "")
}

func (p afiPreferenceRecord) expireBefore(now time.Time) time.Time {
	var cutoff time.Time
	if p.RetentionDays > 0 {
		cutoff = now.UTC().AddDate(0, 0, -p.RetentionDays)
	}
	if p.ExpiryFloor != nil && p.ExpiryFloor.After(cutoff) {
		cutoff = *p.ExpiryFloor
	}
	return cutoff
}

// afiRetentionCursor is a disk-only checkpoint for an empty or partially
// expired transcript. Its sequence remains valid for incremental readers.
const afiRetentionCursor = "retention_cursor"

type afiRetention struct {
	rev, seq   int
	nextExpiry time.Time
}

// retainedAfiEntriesLocked applies retention to a private conversation.
// agentDesk.mu serializes the compacted transcript against normal appends.
func (h *Handler) retainedAfiEntriesLocked(seat agentSeat, agent *wsAgent, prefs afiPreferenceState, now time.Time) []api.AgentEntry {
	cutoff := prefs.expireBefore(now)
	if cutoff.IsZero() || agent.seq == 0 {
		return agent.entries
	}
	previous := agent.retention
	expiring := !previous.nextExpiry.IsZero() && !now.Before(previous.nextExpiry)
	if previous.rev == prefs.Rev && previous.seq == agent.seq && !expiring {
		return agent.entries
	}

	kept := make([]api.AgentEntry, 0, len(agent.entries))
	var nextExpiry time.Time
	for _, entry := range agent.entries {
		at, err := time.Parse(time.RFC3339Nano, entry.At)
		if err != nil || !at.After(cutoff) {
			continue
		}
		kept = append(kept, entry)
		if prefs.RetentionDays > 0 {
			expires := at.UTC().AddDate(0, 0, prefs.RetentionDays)
			if nextExpiry.IsZero() || expires.Before(nextExpiry) {
				nextExpiry = expires
			}
		}
	}

	// On first use or after a policy change, the full in-memory window can
	// hide older entries on disk. Rewrite that bounded window as well.
	if len(kept) != len(agent.entries) || len(kept) == agentEntriesKept && (previous.rev != prefs.Rev || expiring) {
		path := filepath.Join(h.agentDir(seat), agentEntriesFile)
		if err := writeRetainedAfiEntries(path, kept, agent.seq); err != nil {
			// Keep filtering the response and retry compaction on the next read.
			return kept
		}
		// The file now holds only what was kept, and the count follows it.
		agent.messages = chatMessageCount(kept)
	}
	if len(kept) == agentEntriesKept && previous.rev == prefs.Rev && !expiring &&
		!previous.nextExpiry.IsZero() && previous.nextExpiry.Before(nextExpiry) {
		nextExpiry = previous.nextExpiry
	}
	agent.entries = kept
	agent.retention = afiRetention{rev: prefs.Rev, seq: agent.seq, nextExpiry: nextExpiry}
	return kept
}

func writeRetainedAfiEntries(path string, entries []api.AgentEntry, seq int) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, entry := range entries {
		if err := enc.Encode(entry); err != nil {
			return err
		}
	}
	if len(entries) == 0 || entries[len(entries)-1].Seq < seq {
		if err := enc.Encode(api.AgentEntry{Kind: afiRetentionCursor, Seq: seq}); err != nil {
			return err
		}
	}
	return writeFileAtomic(path, buf.Bytes())
}

// afiSessionDir isolates positive retention turns from persisted SDK state.
// Disabling retention resumes ordinary session persistence in a fresh
// directory, so opaque SDK messages from an older epoch stay out of context.
func afiSessionDir(base string, prefs afiPreferenceState) (dir string, clean func(), err error) {
	if prefs.RetentionDays > 0 {
		dir, err = os.MkdirTemp(base, "private-turn-")
		if err != nil {
			return "", nil, err
		}
		return dir, func() { _ = os.RemoveAll(dir) }, nil
	}
	if prefs.ModelEpoch == 0 {
		return base, nil, nil
	}
	dir = filepath.Join(base, "retention-"+strconv.Itoa(prefs.ModelEpoch))
	return dir, nil, os.MkdirAll(dir, 0o700)
}
