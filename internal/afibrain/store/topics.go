package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// ErrTopicClosed refuses a fact or an Ask on a Topic that is no longer open.
var ErrTopicClosed = errors.New("afibrain: that topic is closed")

// ErrChannelNameTaken refuses a second channel (collection) with the same
// name in one scope; Afi reuses the existing channel instead.
var ErrChannelNameTaken = errors.New("afibrain: a channel with that name already exists")

// ErrKeyOpen refuses a second open Topic with the same key in one scope.
var ErrKeyOpen = errors.New("afibrain: an open topic already tracks that key")

// ListFilter narrows ListTopics. The zero value lists every live
// (non-archived) Topic of the scope with its current facts.
type ListFilter struct {
	Class           ab.Class
	CollectionID    string
	IncludeArchived bool
	States          []ab.TopicState
	// AllFacts fills superseded facts too (history); otherwise only current.
	AllFacts bool
}

// FactInput is one value proposed for a Topic slot.
type FactInput struct {
	Slot       string
	Value      string
	ValidFrom  *time.Time
	ValidTo    *time.Time
	Confidence float64
	Signal     string
	Origin     string
}

// SetFactResult says what SetFact did. Rev is the Topic's revision after the
// call (unchanged when nothing changed).
type SetFactResult struct {
	Fact       ab.Fact
	Superseded *ab.Fact
	Changed    bool
	// KeptUser is set when the person's own value was kept over the proposal.
	KeptUser bool
	// Late is set when the proposal was true before the current value (an
	// older version delivered out of order): it went to history only.
	Late bool
	Rev  int64
}

// OpenStates and TerminalStates are the Topic states by kind, the one list
// queries and filters share (the open-key index in schema.go mirrors OpenStates).
var (
	OpenStates     = []ab.TopicState{ab.StateActive, ab.StateWaitingYou, ab.StateWaitingOthers, ab.StateScheduled}
	TerminalStates = []ab.TopicState{ab.StateResolved, ab.StateExpired, ab.StateDismissed}
)

// tpStatesIn is a SQL "state IN (...)" clause and its arguments.
func tpStatesIn(states []ab.TopicState) (string, []any) {
	args := make([]any, len(states))
	for i, st := range states {
		args[i] = string(st)
	}
	return `state IN (?` + strings.Repeat(",?", len(states)-1) + `)`, args
}

// tpInScope limits a child table (by its topic column) to the scope's topics.
const tpInScope = ` IN (SELECT id FROM topics WHERE scope = ?)`

// tpQuerier is a *sql.DB or a *sql.Tx.
type tpQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type tpScanner interface{ Scan(dest ...any) error }

func tpNewID(prefix string) string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("afibrain: random id: %v", err))
	}
	return prefix + hex.EncodeToString(b[:])
}

const tpCols = `id, scope, owner, kind, class, key, title, state, status, next, deadline_at, expires_at,
 importance, sources, results, follows, pinned, rule, closed_at, archived_at, chat_id, started_from,
 origin, seen_seq, muted, shown_rev, fact_rev, created_at, updated_at, rev, channel`

func tpScan(r tpScanner) (ab.Topic, error) {
	var t ab.Topic
	var scope, kind, class, state, status, next, sources, results, rule string
	var deadline, expires, closed, archived, created, updated int64
	var pinned, muted int
	err := r.Scan(&t.ID, &scope, &t.Owner, &kind, &class, &t.Key, &t.Title, &state, &status, &next,
		&deadline, &expires, &t.Importance, &sources, &results, &t.Follows, &pinned, &rule, &closed,
		&archived, &t.ChatID, &t.StartedFrom, &t.Origin, &t.SeenSeq, &muted, &t.ShownRev, &t.FactRev,
		&created, &updated, &t.Rev, &t.Channel)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, err
	}
	t.Scope, t.Kind, t.Class, t.State = ab.Scope(scope), ab.Kind(kind), ab.Class(class), ab.TopicState(state)
	t.DeadlineAt, t.ExpiresAt, t.ClosedAt, t.ArchivedAt = fromMSP(deadline), fromMSP(expires), fromMSP(closed), fromMSP(archived)
	t.CreatedAt, t.UpdatedAt = fromMS(created), fromMS(updated)
	t.Pinned, t.Muted = pinned != 0, muted != 0
	if err := tpUnjson(status, &t.Status); err != nil {
		return t, err
	}
	if err := tpUnjson(next, &t.Next); err != nil {
		return t, err
	}
	if err := tpUnjson(sources, &t.Sources); err != nil {
		return t, err
	}
	if err := tpUnjson(results, &t.Results); err != nil {
		return t, err
	}
	if rule != "" {
		t.Rule = &ab.CollectRule{}
		if err := tpUnjson(rule, t.Rule); err != nil {
			return t, err
		}
	}
	return t, nil
}

func tpUnjson(s string, v any) error {
	if s == "" {
		return nil
	}
	return json.Unmarshal([]byte(s), v)
}

func tpJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

func tpRuleJSON(r *ab.CollectRule) string {
	if r == nil {
		return ""
	}
	return tpJSON(r)
}

func tpBool(b bool) int {
	if b {
		return 1
	}
	return 0
}

// tpLoad reads one Topic row inside the caller's scope; another scope's row
// reads as ErrNotFound.
func tpLoad(ctx context.Context, q tpQuerier, scope ab.Scope, id string) (ab.Topic, error) {
	if !scope.Valid() {
		return ab.Topic{}, ErrNotFound
	}
	return tpScan(q.QueryRowContext(ctx, `SELECT `+tpCols+` FROM topics WHERE id = ? AND scope = ?`, id, string(scope)))
}

// tpFill adds the derived parts: facts, collections, asks, needs-you and the
// post counters.
func tpFill(ctx context.Context, q tpQuerier, t *ab.Topic, allFacts bool) error {
	facts, err := tpFacts(ctx, q, t.Scope, t.ID, allFacts)
	if err != nil {
		return err
	}
	t.Facts = facts
	t.Collections = nil
	if t.Channel != "" {
		t.Collections = []string{t.Channel}
	}
	rows, err := q.QueryContext(ctx, `SELECT id, closed_at, kind FROM asks WHERE topic_id = ? AND scope = ? ORDER BY opened_at, id`, t.ID, string(t.Scope))
	t.Asks, t.NeedsYou = nil, 0
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, kind string
		var closed int64
		if err := rows.Scan(&id, &closed, &kind); err != nil {
			rows.Close()
			return err
		}
		t.Asks = append(t.Asks, id)
		if closed == 0 && !HomeAsk(kind) {
			t.NeedsYou++
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var seq, at int64
	err = q.QueryRowContext(ctx, `SELECT seq, at FROM topic_posts WHERE topic_id = ? AND topic_id`+tpInScope+` ORDER BY seq DESC LIMIT 1`, t.ID, string(t.Scope)).Scan(&seq, &at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	t.LastPostSeq, t.LastPostAt = seq, fromMSP(at)
	return nil
}

const tpFactCols = `id, scope, topic_id, slot, subject, predicate, value, valid_from, valid_to, recorded_at,
 invalid_at, superseded_by, confidence, source_signal, origin`

func tpScanFact(r tpScanner) (ab.Fact, error) {
	var f ab.Fact
	var scope string
	var from, to, rec, inv int64
	err := r.Scan(&f.ID, &scope, &f.TopicID, &f.Slot, &f.Subject, &f.Predicate, &f.Value, &from, &to, &rec,
		&inv, &f.SupersededBy, &f.Confidence, &f.SourceSignal, &f.Origin)
	if err != nil {
		return f, err
	}
	f.Scope = ab.Scope(scope)
	f.ValidFrom, f.ValidTo, f.RecordedAt, f.InvalidAt = fromMSP(from), fromMSP(to), fromMS(rec), fromMSP(inv)
	return f, nil
}

func tpFacts(ctx context.Context, q tpQuerier, scope ab.Scope, topicID string, all bool) ([]ab.Fact, error) {
	query := `SELECT ` + tpFactCols + ` FROM facts WHERE topic_id = ? AND scope = ?`
	if !all {
		query += ` AND invalid_at = 0 AND superseded_by = ''`
	}
	rows, err := q.QueryContext(ctx, query+` ORDER BY recorded_at, rowid`, topicID, string(scope))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ab.Fact
	for rows.Next() {
		f, err := tpScanFact(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func tpEvent(ctx context.Context, q tpQuerier, topicID string, at time.Time, e ab.TopicEvent) error {
	_, err := q.ExecContext(ctx, `INSERT INTO topic_events(topic_id, at, kind, slot, from_v, to_v, signal, note) VALUES (?,?,?,?,?,?,?,?)`,
		topicID, ms(at), e.Kind, e.Slot, e.From, e.To, e.Signal, e.Note)
	return err
}

// tpSave writes every stored column, guarded by the previous revision.
func tpSave(ctx context.Context, q tpQuerier, t ab.Topic, prevRev int64) error {
	res, err := q.ExecContext(ctx, `UPDATE topics SET owner=?, title=?, state=?, status=?, next=?, deadline_at=?,
 expires_at=?, importance=?, sources=?, results=?, follows=?, pinned=?, rule=?, closed_at=?, archived_at=?,
 chat_id=?, started_from=?, origin=?, seen_seq=?, muted=?, shown_rev=?, fact_rev=?, updated_at=?, rev=?
 WHERE id=? AND scope=? AND rev=?`,
		t.Owner, t.Title, string(t.State), tpJSON(t.Status), tpJSON(t.Next), msp(t.DeadlineAt),
		msp(t.ExpiresAt), int(t.Importance), tpJSON(t.Sources), tpJSON(t.Results), t.Follows, tpBool(t.Pinned),
		tpRuleJSON(t.Rule), msp(t.ClosedAt), msp(t.ArchivedAt), t.ChatID, t.StartedFrom, t.Origin, t.SeenSeq,
		tpBool(t.Muted), t.ShownRev, t.FactRev, ms(t.UpdatedAt), t.Rev, t.ID, string(t.Scope), prevRev)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrStale
	}
	return nil
}

func tpIsUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// tpUniqueErr maps a unique-index violation on topics to the error the person
// can act on.
func tpUniqueErr(err error) error {
	if !tpIsUniqueErr(err) {
		return err
	}
	if strings.Contains(err.Error(), "topics.name") {
		return ErrChannelNameTaken
	}
	return ErrKeyOpen
}

// CreateTopic stores a new Topic and records its "created" event. Facts,
// Collections, Asks, NeedsYou and the post counters are derived: set facts
// with SetFact, a thread's channel with AddMember, Asks with OpenAsk. A
// collection (channel) is always pinned and its name is its Title as one
// lowercase word (afibrain.ChannelName), unique per scope
// (ErrChannelNameTaken). Only one open Topic per (scope, key) may exist
// (ErrKeyOpen).
func (s *Store) CreateTopic(ctx context.Context, t ab.Topic) (ab.Topic, error) {
	if !t.Scope.Valid() {
		return ab.Topic{}, ab.ErrScopeWall
	}
	t.Key, t.Title = strings.TrimSpace(t.Key), strings.TrimSpace(t.Title)
	if t.Key == "" || t.Title == "" || t.Kind == "" {
		return ab.Topic{}, errors.New("afibrain: a topic needs a kind, a key and a title")
	}
	if t.Class == "" {
		t.Class = ab.ClassCase
	}
	if t.Class != ab.ClassCase && t.Class != ab.ClassCollection {
		return ab.Topic{}, fmt.Errorf("afibrain: unknown topic class %q", t.Class)
	}
	name := ""
	if t.Class == ab.ClassCollection {
		t.Pinned = true
		if name = ab.ChannelName(t.Title); name == "" {
			return ab.Topic{}, fmt.Errorf("afibrain: a channel name is one lowercase word, not %q", t.Title)
		}
		t.Title = name
	}
	t.Channel = ""
	if t.State == "" {
		t.State = ab.StateActive
	}
	if !t.State.Open() {
		return ab.Topic{}, fmt.Errorf("afibrain: a new topic must be open, not %s", t.State)
	}
	now := s.tpNow(ctx)
	t.ID = tpNewID("tp_")
	t.Importance = t.Importance.Clamp()
	t.CreatedAt, t.UpdatedAt, t.Rev = now, now, 1
	t.ClosedAt, t.ArchivedAt, t.SeenSeq, t.FactRev, t.ShownRev = nil, nil, 0, 0, 0
	err := s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO topics(id, scope, owner, kind, class, key, title, state, status, next,
 deadline_at, expires_at, importance, sources, results, follows, pinned, rule, chat_id, started_from, origin,
 muted, created_at, updated_at, rev, name) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,?)`,
			t.ID, string(t.Scope), t.Owner, string(t.Kind), string(t.Class), t.Key, t.Title, string(t.State),
			tpJSON(t.Status), tpJSON(t.Next), msp(t.DeadlineAt), msp(t.ExpiresAt), int(t.Importance),
			tpJSON(t.Sources), tpJSON(t.Results), t.Follows, tpBool(t.Pinned), tpRuleJSON(t.Rule), t.ChatID,
			t.StartedFrom, t.Origin, tpBool(t.Muted), ms(now), ms(now), name)
		if tpIsUniqueErr(err) {
			return tpUniqueErr(err)
		}
		if err != nil {
			return err
		}
		return tpEvent(ctx, tx, t.ID, now, ab.TopicEvent{Kind: ab.EventCreated, To: string(t.State), Note: t.Follows})
	})
	if err != nil {
		return ab.Topic{}, err
	}
	return s.GetTopic(ctx, t.Scope, t.ID)
}

// GetTopic reads one Topic with its current facts and derived counts.
func (s *Store) GetTopic(ctx context.Context, scope ab.Scope, id string) (ab.Topic, error) {
	t, err := tpLoad(ctx, s.db, scope, id)
	if err != nil {
		return t, err
	}
	return t, tpFill(ctx, s.db, &t, false)
}

// FindChannelByName returns the scope's channel (collection) with that name.
func (s *Store) FindChannelByName(ctx context.Context, scope ab.Scope, name string) (ab.Topic, error) {
	name = ab.ChannelName(name)
	if !scope.Valid() || name == "" {
		return ab.Topic{}, ErrNotFound
	}
	t, err := tpScan(s.db.QueryRowContext(ctx, `SELECT `+tpCols+` FROM topics WHERE scope = ? AND class = 'collection' AND name = ?`, string(scope), name))
	if err != nil {
		return t, err
	}
	return t, tpFill(ctx, s.db, &t, false)
}

// FindOpenByKey returns the open Topic tracking key, or ErrNotFound.
func (s *Store) FindOpenByKey(ctx context.Context, scope ab.Scope, key string) (ab.Topic, error) {
	return s.findByKey(ctx, scope, key, true)
}

// LatestByKey returns the most recent Topic with key in any state (a resolved
// one may reopen; a terminal one is what a new Topic "follows").
func (s *Store) LatestByKey(ctx context.Context, scope ab.Scope, key string) (ab.Topic, error) {
	return s.findByKey(ctx, scope, key, false)
}

func (s *Store) findByKey(ctx context.Context, scope ab.Scope, key string, open bool) (ab.Topic, error) {
	if !scope.Valid() || strings.TrimSpace(key) == "" {
		return ab.Topic{}, ErrNotFound
	}
	q := `SELECT ` + tpCols + ` FROM topics WHERE scope = ? AND key = ?`
	args := []any{string(scope), strings.TrimSpace(key)}
	if open {
		in, sargs := tpStatesIn(OpenStates)
		q += ` AND ` + in
		args = append(args, sargs...)
	}
	t, err := tpScan(s.db.QueryRowContext(ctx, q+` ORDER BY created_at DESC, rowid DESC LIMIT 1`, args...))
	if err != nil {
		return t, err
	}
	return t, tpFill(ctx, s.db, &t, false)
}

// ListTopics lists a scope's Topics, most recently updated first.
func (s *Store) ListTopics(ctx context.Context, scope ab.Scope, f ListFilter) ([]ab.Topic, error) {
	if !scope.Valid() {
		return nil, nil
	}
	q := `SELECT ` + tpCols + ` FROM topics WHERE scope = ?`
	args := []any{string(scope)}
	if f.Class != "" {
		q += ` AND class = ?`
		args = append(args, string(f.Class))
	}
	if !f.IncludeArchived {
		q += ` AND archived_at = 0`
	}
	if len(f.States) > 0 {
		in, sargs := tpStatesIn(f.States)
		q += ` AND ` + in
		args = append(args, sargs...)
	}
	if f.CollectionID != "" {
		q += ` AND channel = ?`
		args = append(args, f.CollectionID)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY updated_at DESC, rowid DESC`, args...)
	if err != nil {
		return nil, err
	}
	var out []ab.Topic
	for rows.Next() {
		t, err := tpScan(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := tpFill(ctx, s.db, &out[i], f.AllFacts); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// UpdateTopic changes a Topic under its expected revision (ErrStale when it
// moved on). fn edits a copy. Identity (id, scope, owner, kind, class, key,
// created) is fixed, and derived parts (facts, members, asks, post counters,
// fact/seen revisions) are owned by their own methods, so fn's edits to them
// are dropped; a thread's channel moves only through AddMember and
// RemoveMember. Renaming a channel (its Title) renames its unique name
// (ErrChannelNameTaken when taken). A state change goes through afibrain.Transition and is logged;
// entering a terminal state sets ClosedAt and closes the Topic's open Asks
// silently. ArchivedAt follows afibrain.ArchiveAt and is never set by fn.
// Reopening a resolved Topic is ReopenTopic's job.
func (s *Store) UpdateTopic(ctx context.Context, scope ab.Scope, id string, expectedRev int64, fn func(*ab.Topic) error) (ab.Topic, error) {
	return s.mutateTopic(ctx, scope, id, expectedRev, false, "", fn)
}

// ReopenTopic reopens a resolved Topic to an open state on a signal that
// contradicts the resolution. Expired and dismissed Topics never reopen.
func (s *Store) ReopenTopic(ctx context.Context, scope ab.Scope, id string, expectedRev int64, to ab.TopicState, signal string) (ab.Topic, error) {
	if !to.Open() {
		return ab.Topic{}, fmt.Errorf("afibrain: reopen needs an open state, not %s", to)
	}
	return s.mutateTopic(ctx, scope, id, expectedRev, true, signal, func(t *ab.Topic) error {
		t.State = to
		return nil
	})
}

func (s *Store) mutateTopic(ctx context.Context, scope ab.Scope, id string, expectedRev int64, reopen bool, signal string, fn func(*ab.Topic) error) (ab.Topic, error) {
	err := s.write(ctx, func(tx *sql.Tx) error {
		old, err := tpLoad(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if old.Rev != expectedRev {
			return ErrStale
		}
		if err := tpFill(ctx, tx, &old, false); err != nil {
			return err
		}
		t := old
		t.Status = append([]ab.Segment(nil), old.Status...)
		t.Sources = append([]ab.Link(nil), old.Sources...)
		t.Results = append([]string(nil), old.Results...)
		if old.Rule != nil {
			r := *old.Rule
			t.Rule = &r
		}
		if err := fn(&t); err != nil {
			return err
		}
		if t.ID != old.ID || t.Scope != old.Scope || t.Owner != old.Owner || t.Kind != old.Kind ||
			t.Class != old.Class || t.Key != old.Key || !t.CreatedAt.Equal(old.CreatedAt) {
			return errors.New("afibrain: a topic's identity cannot change")
		}
		if t.Class == ab.ClassCollection && t.Title != old.Title {
			if err := tpRenameChannel(ctx, tx, &t); err != nil {
				return err
			}
		}
		t.Facts, t.Collections, t.Asks, t.NeedsYou = old.Facts, old.Collections, old.Asks, old.NeedsYou
		t.LastPostSeq, t.LastPostAt, t.FactRev, t.SeenSeq = old.LastPostSeq, old.LastPostAt, old.FactRev, old.SeenSeq
		t.ArchivedAt, t.Channel = old.ArchivedAt, old.Channel
		if t.Class == ab.ClassCollection {
			t.Pinned = true
		}
		t.Importance = t.Importance.Clamp()
		now := s.tpNow(ctx)
		if t.State != old.State {
			to, err := ab.Transition(old.State, ab.Move{To: t.State, Reopen: reopen})
			if err != nil {
				return err
			}
			t.State = to
			kind := ab.EventState
			if to == ab.StateExpired {
				kind = ab.EventExpired
			}
			if err := tpEvent(ctx, tx, t.ID, now, ab.TopicEvent{Kind: kind, From: string(old.State), To: string(to), Signal: signal}); err != nil {
				return err
			}
			switch {
			case to.Open():
				t.ClosedAt, t.ArchivedAt = nil, nil
			case old.State.Open():
				if t.ClosedAt == nil {
					c := now
					t.ClosedAt = &c
				}
				// The thread's questions close with it; a home-chat question
				// anchored on it (HomeAsk) stays for the person to answer.
				if _, err := tx.ExecContext(ctx, `UPDATE asks SET closed_at = ? WHERE topic_id = ? AND scope = ? AND closed_at = 0 AND kind != ?`, ms(now), t.ID, string(t.Scope), AskChannelCreate); err != nil {
					return err
				}
			}
		} else if t.State.Open() {
			t.ClosedAt = nil
		} else {
			t.ClosedAt = old.ClosedAt
		}
		if at := ab.ArchiveAt(t); at == nil {
			t.ArchivedAt = nil
		} else if t.ArchivedAt == nil && !at.After(now) {
			a := now
			t.ArchivedAt = &a
		}
		t.UpdatedAt = now
		t.Rev = old.Rev + 1
		return tpSave(ctx, tx, t, old.Rev)
	})
	if err != nil {
		return ab.Topic{}, err
	}
	return s.GetTopic(ctx, scope, id)
}

// tpRenameChannel renames a channel: its title becomes its new unique name.
func tpRenameChannel(ctx context.Context, q tpQuerier, t *ab.Topic) error {
	name := ab.ChannelName(t.Title)
	if name == "" {
		return fmt.Errorf("afibrain: a channel name is one lowercase word, not %q", t.Title)
	}
	t.Title = name
	_, err := q.ExecContext(ctx, `UPDATE topics SET name = ? WHERE id = ? AND scope = ?`, name, t.ID, string(t.Scope))
	return tpUniqueErr(err)
}

// fromPerson reports whether a fact came from the person (typed, or their
// answer to an Ask), which outranks what Afi inferred.
func fromPerson(origin string) bool { return origin == ab.OriginUser || origin == ab.OriginAnswer }

// validBefore reports whether a proposed fact became true before the current
// one did (both with a ValidFrom): an older value delivered late.
func validBefore(in FactInput, cur ab.Fact) bool {
	return in.ValidFrom != nil && cur.ValidFrom != nil && in.ValidFrom.Before(*cur.ValidFrom)
}

// validAfter reports whether a proposed fact became true after an existing
// one did. A fact without ValidFrom counts as true from when Afi recorded it.
func validAfter(in FactInput, old ab.Fact) bool {
	if in.ValidFrom == nil {
		return false
	}
	since := old.RecordedAt
	if old.ValidFrom != nil {
		since = *old.ValidFrom
	}
	return in.ValidFrom.After(since)
}

// SetFact puts a value in one of the Topic's slots under the Topic's expected
// revision.
//
//   - The slot must belong to the Topic's kind.
//   - The same value already current in the slot is a no-op (Changed false).
//   - A new value supersedes the current one: the old row gets invalid_at and
//     superseded_by and moves to history; fact_superseded and fact_set events
//     are appended; fact_rev and rev go up; the status line and expiry are
//     recomposed from current facts only.
//   - The person wins: a fact the person gave (origin user or answer) is
//     superseded only by another fact from the person, or by one whose
//     ValidFrom is later than the person's (their ValidFrom, else when they
//     said it): the world moved on since. Otherwise the person's value is
//     kept (KeptUser, Changed false).
//   - Bi-temporal: a value whose ValidFrom is before the current value's
//     (an older version delivered late) never wins. It is recorded in
//     history only, superseded by the current value (Late, Changed false).
func (s *Store) SetFact(ctx context.Context, scope ab.Scope, topicID string, expectedRev int64, in FactInput) (SetFactResult, error) {
	in.Slot, in.Value = strings.TrimSpace(in.Slot), strings.TrimSpace(in.Value)
	if in.Value == "" {
		return SetFactResult{}, errors.New("afibrain: a fact needs a value")
	}
	if in.Origin == "" {
		in.Origin = ab.OriginInferred
	}
	if in.Confidence <= 0 {
		in.Confidence = 1
	}
	var out SetFactResult
	err := s.write(ctx, func(tx *sql.Tx) error {
		t, err := tpLoad(ctx, tx, scope, topicID)
		if err != nil {
			return err
		}
		if t.Rev != expectedRev {
			return ErrStale
		}
		if !t.State.Open() {
			return ErrTopicClosed
		}
		spec := ab.Default.Kind(t.Kind)
		if !spec.HasSlot(in.Slot) {
			return fmt.Errorf("afibrain: %s has no slot %q", t.Kind, in.Slot)
		}
		cur, err := tpFacts(ctx, tx, scope, topicID, false)
		if err != nil {
			return err
		}
		var old *ab.Fact
		for i := range cur {
			if cur[i].Slot == in.Slot {
				old = &cur[i]
			}
		}
		out.Rev = t.Rev
		if old != nil && old.Value == in.Value {
			out.Fact = *old
			return nil
		}
		if old != nil && fromPerson(old.Origin) && !fromPerson(in.Origin) && !validAfter(in, *old) {
			out.Fact, out.KeptUser = *old, true
			return nil
		}
		now := s.tpNow(ctx)
		nf := ab.Fact{ID: tpNewID("fa_"), Scope: scope, TopicID: topicID, Slot: in.Slot, Value: in.Value,
			ValidFrom: in.ValidFrom, ValidTo: in.ValidTo, RecordedAt: now, Confidence: in.Confidence,
			SourceSignal: in.Signal, Origin: in.Origin}
		if old != nil && validBefore(in, *old) {
			// A late arrival: it was true before the current value, so it goes
			// straight to history, superseded by the value that replaced it.
			nf.InvalidAt, nf.SupersededBy = &now, old.ID
			if _, err := tx.ExecContext(ctx, `INSERT INTO facts(id, scope, topic_id, slot, value, valid_from, valid_to,
 recorded_at, confidence, source_signal, origin, invalid_at, superseded_by) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				nf.ID, string(scope), topicID, nf.Slot, nf.Value, msp(nf.ValidFrom), msp(nf.ValidTo), ms(now),
				nf.Confidence, nf.SourceSignal, nf.Origin, ms(now), old.ID); err != nil {
				return err
			}
			out.Fact, out.Late = nf, true
			return tpEvent(ctx, tx, topicID, now, ab.TopicEvent{Kind: ab.EventFactSet, Slot: in.Slot, To: nf.Value,
				Signal: in.Signal, Note: "late: older than the current value"})
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO facts(id, scope, topic_id, slot, value, valid_from, valid_to,
 recorded_at, confidence, source_signal, origin) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			nf.ID, string(scope), topicID, nf.Slot, nf.Value, msp(nf.ValidFrom), msp(nf.ValidTo), ms(now),
			nf.Confidence, nf.SourceSignal, nf.Origin); err != nil {
			return err
		}
		if old != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE facts SET invalid_at = ?, superseded_by = ? WHERE id = ? AND scope = ?`,
				ms(now), nf.ID, old.ID, string(scope)); err != nil {
				return err
			}
			sup := *old
			inv := now
			sup.InvalidAt, sup.SupersededBy = &inv, nf.ID
			out.Superseded = &sup
			if err := tpEvent(ctx, tx, topicID, now, ab.TopicEvent{Kind: ab.EventSuperseded, Slot: in.Slot, From: old.Value, To: nf.Value, Signal: in.Signal}); err != nil {
				return err
			}
		}
		if err := tpEvent(ctx, tx, topicID, now, ab.TopicEvent{Kind: ab.EventFactSet, Slot: in.Slot, To: nf.Value, Signal: in.Signal, Note: in.Origin}); err != nil {
			return err
		}
		t.Facts, err = tpFacts(ctx, tx, scope, topicID, false)
		if err != nil {
			return err
		}
		t.Status = ComposeStatus(t)
		if spec.Expiry != nil {
			if at := spec.Expiry(t, now); at != nil {
				t.ExpiresAt = at
			}
		}
		prev := t.Rev
		t.FactRev++
		t.Rev++
		t.UpdatedAt = now
		if err := tpSave(ctx, tx, t, prev); err != nil {
			return err
		}
		out.Fact, out.Changed, out.Rev = nf, true, t.Rev
		return nil
	})
	return out, err
}

// statusSlots is how many current slot values the default status line shows.
const statusSlots = 3

// ComposeStatus is the Topic's one line of current truth, from current facts
// only: the kind's own Status, or the first few current slot values in the
// kind's slot order joined by " · ".
func ComposeStatus(t ab.Topic) []ab.Segment {
	spec := ab.Default.Kind(t.Kind)
	if spec.Status != nil {
		return spec.Status(t)
	}
	var parts []string
	for _, slot := range spec.Slots {
		if f, ok := t.CurrentFact(slot); ok {
			parts = append(parts, f.Value)
			if len(parts) == statusSlots {
				break
			}
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return []ab.Segment{ab.T(strings.Join(parts, " · "))}
}

// FactHistory lists every fact the Topic has held, superseded ones included,
// in the order Afi learned them.
func (s *Store) FactHistory(ctx context.Context, scope ab.Scope, topicID string) ([]ab.Fact, error) {
	if _, err := tpLoad(ctx, s.db, scope, topicID); err != nil {
		return nil, err
	}
	return tpFacts(ctx, s.db, scope, topicID, true)
}

// Events lists the Topic's append-only history, oldest first.
func (s *Store) Events(ctx context.Context, scope ab.Scope, topicID string) ([]ab.TopicEvent, error) {
	if _, err := tpLoad(ctx, s.db, scope, topicID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT seq, topic_id, at, kind, slot, from_v, to_v, signal, note FROM topic_events WHERE topic_id = ? AND topic_id`+tpInScope+` ORDER BY seq`, topicID, string(scope))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ab.TopicEvent
	for rows.Next() {
		var e ab.TopicEvent
		var at int64
		if err := rows.Scan(&e.Seq, &e.TopicID, &at, &e.Kind, &e.Slot, &e.From, &e.To, &e.Signal, &e.Note); err != nil {
			return nil, err
		}
		e.At = fromMS(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

type tpAtKey struct{}

// WithAt makes the brain's topic, fact, post and Ask writes under ctx happen
// "as of" at: created/recorded/event times use it instead of the store clock.
// A history backfill (the first mail or calendar connect) replays 30 days of
// signals this way. The zero time means the store clock.
func WithAt(ctx context.Context, at time.Time) context.Context {
	if at.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, tpAtKey{}, at.UTC())
}

// tpNow is the write time for ctx: WithAt's time, else the store clock.
func (s *Store) tpNow(ctx context.Context) time.Time {
	if at, ok := ctx.Value(tpAtKey{}).(time.Time); ok {
		return at
	}
	return s.now()
}
