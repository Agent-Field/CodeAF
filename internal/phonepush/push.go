// Package phonepush turns authorized phone feed rows into encrypted deliveries.
package phonepush

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/fsreplace"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
	"golang.org/x/crypto/nacl/secretbox"
)

const Version = 1
const DefaultLimit = 12

var ErrParams = errors.New("bad_call")
var ErrUnregistered = errors.New("push token is no longer registered")

type Registration struct {
	V          int               `json:"v"`
	Token      string            `json:"token"`
	Key        []byte            `json:"key"`
	QuietUntil time.Time         `json:"quiet_until,omitzero"`
	DailyLimit *int              `json:"daily_limit,omitempty"`
	Follow     []string          `json:"follow,omitempty"`
	Activities map[string]string `json:"activities,omitempty"`
}

func (p Registration) Valid() bool {
	if p.V != Version || !validToken(p.Token) || len(p.Key) != 32 || len(p.Follow) > 32 ||
		len(p.Activities) > 8 || p.DailyLimit != nil && (*p.DailyLimit < 0 || *p.DailyLimit > 50) {
		return false
	}
	for _, id := range p.Follow {
		if !phoneops.ValidKey(id) {
			return false
		}
	}
	for id, token := range p.Activities {
		if !slices.Contains(p.Follow, id) || !validToken(token) {
			return false
		}
	}
	return true
}

func validToken(token string) bool {
	if len(token) < 32 || len(token) > 256 {
		return false
	}
	_, err := hex.DecodeString(token)
	return err == nil
}

type Message struct {
	Token      string
	Type       string
	CollapseID string
	Expires    time.Time
	Payload    []byte
}

type Sender interface {
	Send(context.Context, Message) error
}

type DevSink func(string, ...any)

func (log DevSink) Send(_ context.Context, m Message) error {
	log("phone push %s %s %s", m.Type, m.CollapseID, m.Payload)
	return nil
}

type Event struct {
	V        int            `json:"v"`
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	RowID    string         `json:"row_id"`
	Revision string         `json:"revision"`
	At       time.Time      `json:"at"`
	Row      *phonefeed.Row `json:"row,omitempty"`
}

type delivered struct {
	Revision string `json:"revision"`
	State    string `json:"state"`
}

type registrationState struct {
	Registration
	Decisions map[string]string    `json:"decisions"`
	Progress  map[string]delivered `json:"progress"`
	Activity  map[string]delivered `json:"activity"`
	Day       string               `json:"day"`
	Sent      int                  `json:"sent"`
}

type Store struct {
	Root   string
	Sender Sender
	mu     sync.Mutex
}

func (s *Store) Register(scope string, p Registration) error {
	if !phoneops.ValidKey(scope) || !p.Valid() {
		return ErrParams
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load(scope)
	if err != nil {
		return err
	}
	if state.Token != p.Token || !slices.Equal(state.Key, p.Key) {
		state.Decisions, state.Progress = nil, nil
	}
	for id, token := range state.Activities {
		if p.Activities[id] != token {
			delete(state.Activity, id)
		}
	}
	state.Progress = filterFollow(state.Progress, p.Follow)
	state.Registration = p
	return s.save(scope, state)
}

func (s *Store) Revoke(scope string) error {
	if !phoneops.ValidKey(scope) {
		return ErrParams
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := fsreplace.Remove(s.path(scope))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) Scopes() ([]string, error) {
	rows, err := os.ReadDir(s.Root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var scopes []string
	for _, row := range rows {
		if name := row.Name(); filepath.Ext(name) == ".json" && !row.IsDir() {
			scopes = append(scopes, name[:len(name)-5])
		}
	}
	return scopes, err
}

func (s *Store) Registered(scope string) bool {
	_, err := os.Stat(s.path(scope))
	return err == nil
}

// Reconcile uses one authorized view. A failed read must never pass an empty
// view, since that would withdraw decisions whose current state is unknown.
func (s *Store) Reconcile(ctx context.Context, scope string, rows []phonefeed.Row, now time.Time) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() {
		if errors.Is(err, ErrUnregistered) {
			err = fsreplace.Remove(s.path(scope))
		}
	}()
	state, err := s.load(scope)
	if err != nil || state.Token == "" {
		return err
	}
	byID := map[string]phonefeed.Row{}
	blocking := map[string]phonefeed.Row{}
	for _, row := range rows {
		byID[row.ID] = row
		if row.Kind == "decision" && row.State == "waiting" && row.BlockingCount > 0 && len(row.Actions) > 0 {
			blocking[row.ID] = row
		}
	}
	day := now.UTC().Format(time.DateOnly)
	if state.Day != day {
		state.Day, state.Sent = day, 0
	}
	if state.Decisions == nil {
		state.Decisions = map[string]string{}
	}
	if state.Progress == nil {
		state.Progress = map[string]delivered{}
	}
	if state.Activity == nil {
		state.Activity = map[string]delivered{}
	}
	saveSend := func(id, revision, kind string, row *phonefeed.Row) error {
		event := Event{V: Version, ID: phonefeed.Revision([]string{scope, id, revision, kind}), Kind: kind, RowID: id, Revision: revision, At: now.UTC(), Row: row}
		return sendEvent(ctx, s.Sender, state.Registration, event)
	}
	for _, id := range slices.Sorted(maps.Keys(state.Decisions)) {
		if _, ok := blocking[id]; ok {
			continue
		}
		if err := saveSend(id, state.Decisions[id], "withdrawn", nil); err != nil {
			return err
		}
		delete(state.Decisions, id)
		if err := s.save(scope, state); err != nil {
			return err
		}
	}
	limit := DefaultLimit
	if state.DailyLimit != nil {
		limit = *state.DailyLimit
	}
	canNotify := func() bool {
		return !now.Before(state.QuietUntil) && state.Sent < limit
	}
	for _, id := range slices.Sorted(maps.Keys(blocking)) {
		row := blocking[id]
		if state.Decisions[id] == row.Revision || !canNotify() {
			continue
		}
		if err := saveSend(id, row.Revision, "blocking", &row); err != nil {
			return err
		}
		state.Decisions[id] = row.Revision
		state.Sent++
		if err := s.save(scope, state); err != nil {
			return err
		}
	}
	for _, id := range state.Follow {
		row, present := byID[id]
		if !present || row.Kind == "decision" || row.Kind == "spend" {
			if token := state.Activities[id]; token != "" {
				if err := s.endActivity(ctx, scope, &state, id, token, now); err != nil {
					return err
				}
			}
			continue
		}
		next := delivered{Revision: row.Revision, State: row.State}
		previous := state.Progress[id]
		// An idle chat is a completion only after we have observed it active.
		finished := completed(row.State) || returnedToIdle(row.State, previous.State)
		if previous != next {
			if previous.State == "" && (row.State == "idle" || finished && row.Kind == "chat") {
				state.Progress[id] = next
				if err := s.save(scope, state); err != nil {
					return err
				}
			} else if canNotify() {
				kind := "progress"
				if finished {
					kind = "completed"
				}
				if err := saveSend(id, row.Revision, kind, &row); err != nil {
					return err
				}
				state.Progress[id] = next
				state.Sent++
				if err := s.save(scope, state); err != nil {
					return err
				}
			}
		}
		if token := state.Activities[id]; token != "" {
			activity := state.Activity[id]
			// Activity updates track work even while alert delivery is paused.
			if finished || returnedToIdle(row.State, activity.State) {
				if err := s.endActivity(ctx, scope, &state, id, token, now); err != nil {
					return err
				}
			} else if activity != next {
				if err := sendActivity(ctx, s.Sender, scope, id, token, "update", row.State, now); errors.Is(err, ErrUnregistered) {
					delete(state.Activities, id)
				} else if err != nil {
					return err
				}
				state.Activity[id] = next
				if err := s.save(scope, state); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func filterFollow(progress map[string]delivered, follow []string) map[string]delivered {
	for id := range progress {
		if !slices.Contains(follow, id) {
			delete(progress, id)
		}
	}
	return progress
}

func returnedToIdle(state, previous string) bool {
	return state == "idle" && previous != "" && previous != "idle"
}

func completed(state string) bool {
	switch state {
	case "finished", "done", "merged", "failed", "stopped", "closed", "completed", "cancelled", "incomplete":
		return true
	}
	return false
}

func (s *Store) endActivity(ctx context.Context, scope string, state *registrationState, id, token string, now time.Time) error {
	if err := sendActivity(ctx, s.Sender, scope, id, token, "end", "Ended", now); err != nil && !errors.Is(err, ErrUnregistered) {
		return err
	}
	delete(state.Activities, id)
	delete(state.Activity, id)
	return s.save(scope, *state)
}

func sendEvent(ctx context.Context, sender Sender, p Registration, event Event) error {
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if len(raw) > 2600 && event.Row != nil {
		row := *event.Row
		row.Evidence, row.Choices, row.Scopes = nil, nil, nil
		event.Row = &row
		raw, err = json.Marshal(event)
		if err != nil {
			return err
		}
	}
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	sealed := secretbox.Seal(nonce[:len(nonce):len(nonce)], raw, &nonce, (*[32]byte)(p.Key))
	aps := map[string]any{"content-available": 1}
	kind := "background"
	if event.Kind != "withdrawn" {
		kind = "alert"
		aps["alert"] = map[string]string{"title": "Work update"}
		aps["mutable-content"] = 1
	}
	payload, err := json.Marshal(map[string]any{"aps": aps, "phone_v": Version, "sealed": sealed})
	if err != nil {
		return err
	}
	return sender.Send(ctx, Message{Token: p.Token, Type: kind, CollapseID: event.ID, Expires: event.At.Add(15 * time.Minute), Payload: payload})
}

func sendActivity(ctx context.Context, sender Sender, scope, id, token, event, state string, now time.Time) error {
	payload, err := json.Marshal(map[string]any{"aps": map[string]any{
		"timestamp": now.Unix(), "event": event, "content-state": map[string]string{"line": state},
	}})
	if err != nil {
		return err
	}
	return sender.Send(ctx, Message{Token: token, Type: "liveactivity", CollapseID: phonefeed.Revision([]string{scope, id, event}), Expires: now.Add(5 * time.Minute), Payload: payload})
}

func (s *Store) path(scope string) string { return filepath.Join(s.Root, scope+".json") }

func (s *Store) load(scope string) (state registrationState, err error) {
	if !phoneops.ValidKey(scope) {
		return state, ErrParams
	}
	raw, err := os.ReadFile(s.path(scope))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(raw, &state)
	return state, err
}

func (s *Store) save(scope string, state registrationState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Root, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.Root, ".push-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return fsreplace.Rename(f.Name(), s.path(scope))
}
