package store

// memory.go is semantic memory: (subject, predicate, value) facts with
// topic_id empty. Topic slot facts share the table and belong to topics.go;
// every query here filters on topic_id = ''.
//
// ── THE LAWS ──
//
//   - NOTHING IS OVERWRITTEN. A new value for the same (scope, subject,
//     predicate) sets invalid_at and superseded_by on the old row and inserts a
//     new one. History reads every row.
//   - THE PERSON ALWAYS WINS. An inferred fact never supersedes one the person
//     stated (user, answer, migrated); it is refused with [ErrUserFactWins] and
//     recorded nowhere.
//   - FORGET IS REAL. [Store.ForgetFact] hard-deletes the whole chain and keeps
//     only a sha256 suppression hash, so the same inference cannot re-teach it.
//     Only the person's own word (origin user) clears it.
//   - MIGRATED NOTES ARE KEYED BY THEIR NOTE. Many notes share subject "you",
//     predicate "note"; they supersede along migrated_from, never each other.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
)

// ErrUserFactWins refuses an inferred fact that contradicts one the person stated.
var ErrUserFactWins = errors.New("afibrain: you said otherwise, and what you say wins")

// ErrSuppressed refuses re-learning a fact the person told Afi to forget.
var ErrSuppressed = errors.New("afibrain: you asked Afi to forget that")

// FactInput is one semantic fact to record.
type FactInput struct {
	Subject    string
	Predicate  string
	Value      string
	ValidFrom  *time.Time
	ValidTo    *time.Time
	Confidence float64 // 0 reads as 1 for the person's facts, 0.7 for inferred
	Importance afibrain.Importance
	Signal     string // source signal id
	Origin     string // afibrain.Origin*
}

// MemoryFact is a semantic fact with the memory columns the core Fact leaves out.
type MemoryFact struct {
	afibrain.Fact
	Importance afibrain.Importance `json:"importance"`
	// ConfirmedAt is when the fact was last reconfirmed; zero is RecordedAt.
	ConfirmedAt  time.Time `json:"confirmedAt"`
	LastAccessAt time.Time `json:"lastAccessAt"`
	MigratedFrom string    `json:"migratedFrom,omitempty"`
	// SourceSubject is the source signal's subject line, when it has one.
	SourceSubject string `json:"sourceSubject,omitempty"`
}

// Reconfirmed is when the fact was last said: ConfirmedAt, or RecordedAt.
func (f MemoryFact) Reconfirmed() time.Time {
	if f.ConfirmedAt.IsZero() {
		return f.RecordedAt
	}
	return f.ConfirmedAt
}

// FactFilter narrows CurrentFacts. Empty fields match anything; subject and
// predicate compare case-insensitively.
type FactFilter struct {
	Subject   string
	Predicate string
	Origin    string
}

// PersonOrigin reports whether a fact came from the person (stated, answered
// or migrated from their notes) rather than inferred.
func PersonOrigin(origin string) bool {
	switch origin {
	case afibrain.OriginUser, afibrain.OriginAnswer, afibrain.OriginMigrated:
		return true
	}
	return false
}

func validOrigin(origin string) bool {
	return PersonOrigin(origin) || origin == afibrain.OriginInferred
}

// AddFact records a semantic fact, superseding the current one with the same
// (scope, subject, predicate) when the value differs and reconfirming it when
// it does not.
func (s *Store) AddFact(ctx context.Context, scope afibrain.Scope, in FactInput) (MemoryFact, error) {
	in, err := normalizeFact(scope, in)
	if err != nil {
		return MemoryFact{}, err
	}
	if err := s.ensureMemory(ctx); err != nil {
		return MemoryFact{}, err
	}
	now := s.now()
	var out MemoryFact
	err = s.write(ctx, func(tx *sql.Tx) error {
		hash := suppressionHash(scope, foldASCII(in.Subject), foldASCII(in.Predicate))
		if err := checkSuppressed(ctx, tx, hash, in.Origin); err != nil {
			return err
		}
		cur, err := scanFact(tx.QueryRowContext(ctx, selectFact+`
			WHERE f.scope = ? AND f.topic_id = '' AND f.invalid_at = 0 AND f.migrated_from = ''
			  AND lower(f.subject) = ? AND lower(f.predicate) = ?
			ORDER BY f.recorded_at DESC LIMIT 1`, string(scope), foldASCII(in.Subject), foldASCII(in.Predicate)))
		if errors.Is(err, ErrNotFound) {
			out, err = insertFact(ctx, tx, scope, in, "", now)
			return err
		}
		if err != nil {
			return err
		}
		if PersonOrigin(cur.Origin) && !PersonOrigin(in.Origin) {
			if cur.Value == in.Value {
				out, err = reconfirm(ctx, tx, cur, in, now)
				return err
			}
			return ErrUserFactWins
		}
		if cur.Value == in.Value && (PersonOrigin(cur.Origin) || !PersonOrigin(in.Origin)) {
			out, err = reconfirm(ctx, tx, cur, in, now)
			return err
		}
		out, err = supersede(ctx, tx, cur, in, now)
		return err
	})
	return out, err
}

// EditFact is the person's correction: a new user fact superseding id. A fact
// that is no longer current is stale.
func (s *Store) EditFact(ctx context.Context, scope afibrain.Scope, id, value string) (MemoryFact, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return MemoryFact{}, errors.New("afibrain: a fact needs a value")
	}
	if !scope.Valid() {
		return MemoryFact{}, afibrain.ErrScopeWall
	}
	if err := s.ensureMemory(ctx); err != nil {
		return MemoryFact{}, err
	}
	now := s.now()
	var out MemoryFact
	err := s.write(ctx, func(tx *sql.Tx) error {
		cur, err := factByID(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if !cur.Current() {
			return ErrStale
		}
		in := FactInput{Subject: cur.Subject, Predicate: cur.Predicate, Value: value, ValidFrom: cur.ValidFrom, ValidTo: cur.ValidTo,
			Confidence: 1, Importance: cur.Importance, Origin: afibrain.OriginUser}
		out, err = supersede(ctx, tx, cur, in, now)
		return err
	})
	return out, err
}

// ForgetFact hard-deletes the fact and every row in its supersession chain and
// stores a suppression hash so the same inference cannot re-teach it. For a
// (subject, predicate) fact every older value goes too, including one retired
// without a successor; a migrated note's chain is keyed by its note.
func (s *Store) ForgetFact(ctx context.Context, scope afibrain.Scope, id string) error {
	if !scope.Valid() {
		return afibrain.ErrScopeWall
	}
	if err := s.ensureMemory(ctx); err != nil {
		return err
	}
	now := s.now()
	return s.write(ctx, func(tx *sql.Tx) error {
		f, err := factByID(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		chain, err := factChain(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		from, err := chainMigratedFrom(ctx, tx, scope, chain)
		if err != nil {
			return err
		}
		doomed := chain
		key := suppressionHash(scope, "\x00migrated", from)
		if from == "" {
			key = factSuppression(f)
			if doomed, err = keyChains(ctx, tx, scope, f); err != nil {
				return err
			}
		}
		for _, cid := range doomed {
			if _, err := tx.ExecContext(ctx, `DELETE FROM facts WHERE id = ? AND scope = ? AND topic_id = ''`, cid, string(scope)); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO suppressions (hash, scope, created_at) VALUES (?, ?, ?)
			ON CONFLICT(hash) DO UPDATE SET created_at = excluded.created_at`, key, string(scope), ms(now))
		return err
	})
}

// chainMigratedFrom is the note key a chain carries, or "".
func chainMigratedFrom(ctx context.Context, tx *sql.Tx, scope afibrain.Scope, chain []string) (string, error) {
	for _, cid := range chain {
		var from string
		err := tx.QueryRowContext(ctx, `SELECT migrated_from FROM facts WHERE id = ? AND scope = ?`, cid, string(scope)).Scan(&from)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if from != "" {
			return from, nil
		}
	}
	return "", nil
}

// keyChains is every row of every chain on f's (subject, predicate) that is
// not a migrated note's.
func keyChains(ctx context.Context, tx *sql.Tx, scope afibrain.Scope, f MemoryFact) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM facts WHERE scope = ? AND topic_id = '' AND lower(subject) = ? AND lower(predicate) = ?`,
		string(scope), foldASCII(f.Subject), foldASCII(f.Predicate))
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if seen[id] {
			continue
		}
		chain, err := factChain(ctx, tx, scope, id)
		if err != nil {
			return nil, err
		}
		for _, cid := range chain {
			seen[cid] = true
		}
		from, err := chainMigratedFrom(ctx, tx, scope, chain)
		if err != nil {
			return nil, err
		}
		if from == "" {
			out = append(out, chain...)
		}
	}
	return out, nil
}

// FactByID reads one semantic fact in scope.
func (s *Store) FactByID(ctx context.Context, scope afibrain.Scope, id string) (MemoryFact, error) {
	if err := s.ensureMemory(ctx); err != nil {
		return MemoryFact{}, err
	}
	return factByID(ctx, s.db, scope, id)
}

// CurrentFacts lists the live semantic facts in scope, newest first.
func (s *Store) CurrentFacts(ctx context.Context, scope afibrain.Scope, filter FactFilter) ([]MemoryFact, error) {
	if err := s.ensureMemory(ctx); err != nil {
		return nil, err
	}
	q := selectFact + ` WHERE f.scope = ? AND f.topic_id = '' AND f.invalid_at = 0`
	args := []any{string(scope)}
	if v := foldASCII(filter.Subject); v != "" {
		q += ` AND lower(f.subject) = ?`
		args = append(args, v)
	}
	if v := foldASCII(filter.Predicate); v != "" {
		q += ` AND lower(f.predicate) = ?`
		args = append(args, v)
	}
	if filter.Origin != "" {
		q += ` AND f.origin = ?`
		args = append(args, filter.Origin)
	}
	return queryFacts(ctx, s.db, q+` ORDER BY f.recorded_at DESC, f.id`, args...)
}

// FactHistory is every row ever recorded for (subject, predicate) in scope,
// oldest first: the current one and everything it superseded.
func (s *Store) FactHistory(ctx context.Context, scope afibrain.Scope, subject, predicate string) ([]MemoryFact, error) {
	if err := s.ensureMemory(ctx); err != nil {
		return nil, err
	}
	return queryFacts(ctx, s.db, selectFact+` WHERE f.scope = ? AND f.topic_id = '' AND lower(f.subject) = ? AND lower(f.predicate) = ?
		ORDER BY f.recorded_at, f.rowid`, string(scope), foldASCII(subject), foldASCII(predicate))
}

// Touch records that these facts were retrieved at now. Ids outside scope are
// ignored.
func (s *Store) Touch(ctx context.Context, scope afibrain.Scope, ids []string, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	if err := s.ensureMemory(ctx); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE facts SET last_access_at = ? WHERE id = ? AND scope = ? AND topic_id = ''`, ms(now), id, string(scope)); err != nil {
				return err
			}
		}
		return nil
	})
}

// RetireFact retracts a current fact without a successor (reflection retires
// inferred facts whose confidence decayed away). It stays as history.
func (s *Store) RetireFact(ctx context.Context, scope afibrain.Scope, id string, at time.Time) error {
	if err := s.ensureMemory(ctx); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE facts SET invalid_at = ? WHERE id = ? AND scope = ? AND topic_id = '' AND invalid_at = 0`, ms(at), id, string(scope))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if _, err := factByID(ctx, tx, scope, id); err != nil {
				return err
			}
			return ErrStale
		}
		return nil
	})
}

// PutMigratedFact records the fact migrated from one memory note, keyed by
// from ("note:<id>"). A new value supersedes the note's current fact (the
// key moves to the new row in the same write); the same value is a no-op. A
// note the person told Afi to forget is refused with [ErrSuppressed].
func (s *Store) PutMigratedFact(ctx context.Context, scope afibrain.Scope, from string, in FactInput) (MemoryFact, error) {
	from = strings.TrimSpace(from)
	if from == "" {
		return MemoryFact{}, errors.New("afibrain: a migrated fact needs its source")
	}
	in.Origin = afibrain.OriginMigrated
	in, err := normalizeFact(scope, in)
	if err != nil {
		return MemoryFact{}, err
	}
	if err := s.ensureMemory(ctx); err != nil {
		return MemoryFact{}, err
	}
	now := s.now()
	var out MemoryFact
	err = s.write(ctx, func(tx *sql.Tx) error {
		if err := checkSuppressed(ctx, tx, suppressionHash(scope, "\x00migrated", from), in.Origin); err != nil {
			return err
		}
		cur, err := migratedHead(ctx, tx, scope, from)
		if errors.Is(err, ErrNotFound) {
			out, err = insertFact(ctx, tx, scope, in, from, now)
			return err
		}
		if err != nil {
			return err
		}
		if cur.Value == in.Value {
			out = cur
			return nil
		}
		out, err = supersede(ctx, tx, cur, in, now)
		return err
	})
	return out, err
}

// MigratedFact reads the current fact migrated from one memory note.
func (s *Store) MigratedFact(ctx context.Context, scope afibrain.Scope, from string) (MemoryFact, error) {
	if err := s.ensureMemory(ctx); err != nil {
		return MemoryFact{}, err
	}
	return migratedHead(ctx, s.db, scope, from)
}

// ── internals ──

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const selectFact = `SELECT f.id, f.scope, f.subject, f.predicate, f.value, f.valid_from, f.valid_to, f.recorded_at,
	f.invalid_at, f.superseded_by, f.confidence, f.importance, f.source_signal, f.origin, f.migrated_from,
	f.last_access_at, f.confirmed_at, COALESCE(sg.subject, '')
	FROM facts f LEFT JOIN signals sg ON sg.id = f.source_signal AND sg.scope = f.scope`

type rowScanner interface{ Scan(dest ...any) error }

func scanFact(r rowScanner) (MemoryFact, error) {
	var f MemoryFact
	var scope string
	var vf, vt, rec, inv, last, conf int64
	var imp int
	err := r.Scan(&f.ID, &scope, &f.Subject, &f.Predicate, &f.Value, &vf, &vt, &rec, &inv, &f.SupersededBy,
		&f.Confidence, &imp, &f.SourceSignal, &f.Origin, &f.MigratedFrom, &last, &conf, &f.SourceSubject)
	if errors.Is(err, sql.ErrNoRows) {
		return MemoryFact{}, ErrNotFound
	}
	if err != nil {
		return MemoryFact{}, err
	}
	f.Scope = afibrain.Scope(scope)
	f.ValidFrom, f.ValidTo = fromMSP(vf), fromMSP(vt)
	f.RecordedAt, f.InvalidAt = fromMS(rec), fromMSP(inv)
	f.LastAccessAt, f.ConfirmedAt = fromMS(last), fromMS(conf)
	f.Importance = afibrain.Importance(imp)
	return f, nil
}

func queryFacts(ctx context.Context, q queryer, query string, args ...any) ([]MemoryFact, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemoryFact
	for rows.Next() {
		f, err := scanFact(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func factByID(ctx context.Context, q queryer, scope afibrain.Scope, id string) (MemoryFact, error) {
	if !scope.Valid() {
		return MemoryFact{}, ErrNotFound
	}
	return scanFact(q.QueryRowContext(ctx, selectFact+` WHERE f.id = ? AND f.scope = ? AND f.topic_id = ''`, id, string(scope)))
}

func migratedHead(ctx context.Context, q queryer, scope afibrain.Scope, from string) (MemoryFact, error) {
	return scanFact(q.QueryRowContext(ctx, selectFact+` WHERE f.scope = ? AND f.topic_id = '' AND f.migrated_from = ? AND f.invalid_at = 0`, string(scope), from))
}

func normalizeFact(scope afibrain.Scope, in FactInput) (FactInput, error) {
	if !scope.Valid() {
		return in, afibrain.ErrScopeWall
	}
	in.Subject = strings.TrimSpace(in.Subject)
	in.Predicate = strings.TrimSpace(in.Predicate)
	in.Value = strings.TrimSpace(in.Value)
	if in.Subject == "" || in.Predicate == "" || in.Value == "" {
		return in, errors.New("afibrain: a fact needs a subject, a predicate and a value")
	}
	if !validOrigin(in.Origin) {
		return in, fmt.Errorf("afibrain: unknown fact origin %q", in.Origin)
	}
	switch {
	case in.Confidence <= 0 && PersonOrigin(in.Origin):
		in.Confidence = 1
	case in.Confidence <= 0:
		in.Confidence = 0.7
	case in.Confidence > 1:
		in.Confidence = 1
	}
	in.Importance = in.Importance.Clamp()
	return in, nil
}

func insertFact(ctx context.Context, tx *sql.Tx, scope afibrain.Scope, in FactInput, from string, now time.Time) (MemoryFact, error) {
	id := newMemoryID("fact")
	_, err := tx.ExecContext(ctx, `INSERT INTO facts (id, scope, subject, predicate, value, valid_from, valid_to, recorded_at,
		confidence, importance, source_signal, origin, migrated_from, confirmed_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, string(scope), in.Subject, in.Predicate, in.Value, msp(in.ValidFrom), msp(in.ValidTo), ms(now),
		in.Confidence, int(in.Importance), in.Signal, in.Origin, from, ms(now))
	if err != nil {
		return MemoryFact{}, err
	}
	return factByID(ctx, tx, scope, id)
}

// supersede retracts cur and inserts in as its successor. A migrated note's
// key moves to the successor: it is cleared on cur first so the partial
// unique index holds inside the write.
func supersede(ctx context.Context, tx *sql.Tx, cur MemoryFact, in FactInput, now time.Time) (MemoryFact, error) {
	if cur.MigratedFrom != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE facts SET migrated_from = '' WHERE id = ? AND scope = ?`, cur.ID, string(cur.Scope)); err != nil {
			return MemoryFact{}, err
		}
	}
	next, err := insertFact(ctx, tx, cur.Scope, in, cur.MigratedFrom, now)
	if err != nil {
		return MemoryFact{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE facts SET invalid_at = ?, superseded_by = ? WHERE id = ? AND scope = ?`, ms(now), next.ID, cur.ID, string(cur.Scope)); err != nil {
		return MemoryFact{}, err
	}
	return next, nil
}

func reconfirm(ctx context.Context, tx *sql.Tx, cur MemoryFact, in FactInput, now time.Time) (MemoryFact, error) {
	_, err := tx.ExecContext(ctx, `UPDATE facts SET confirmed_at = ?, confidence = max(confidence, ?), importance = max(importance, ?) WHERE id = ? AND scope = ?`,
		ms(now), in.Confidence, int(in.Importance), cur.ID, string(cur.Scope))
	if err != nil {
		return MemoryFact{}, err
	}
	return factByID(ctx, tx, cur.Scope, cur.ID)
}

// factChain is every row linked to id by superseded_by, both ways.
func factChain(ctx context.Context, tx *sql.Tx, scope afibrain.Scope, id string) ([]string, error) {
	seen := map[string]bool{id: true}
	queue := []string{id}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		rows, err := tx.QueryContext(ctx, `SELECT id FROM facts WHERE scope = ? AND topic_id = '' AND superseded_by = ?
			UNION SELECT superseded_by FROM facts WHERE scope = ? AND topic_id = '' AND id = ? AND superseded_by <> ''`,
			string(scope), cur, string(scope), cur)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var next string
			if err := rows.Scan(&next); err != nil {
				rows.Close()
				return nil, err
			}
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	return out, nil
}

func checkSuppressed(ctx context.Context, tx *sql.Tx, hash, origin string) error {
	if origin == afibrain.OriginUser {
		// The person's own word clears a forget.
		_, err := tx.ExecContext(ctx, `DELETE FROM suppressions WHERE hash = ?`, hash)
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM suppressions WHERE hash = ?`, hash).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrSuppressed
	}
	return nil
}

func factSuppression(f MemoryFact) string {
	if f.MigratedFrom != "" {
		return suppressionHash(f.Scope, "\x00migrated", f.MigratedFrom)
	}
	return suppressionHash(f.Scope, foldASCII(f.Subject), foldASCII(f.Predicate))
}

// suppressionHash is sha256(scope|subject|predicate): what was forgotten is
// not kept, only that something with this key was.
func suppressionHash(scope afibrain.Scope, subject, predicate string) string {
	h := sha256.Sum256([]byte(string(scope) + "|" + subject + "|" + predicate))
	return hex.EncodeToString(h[:])
}

// foldASCII trims and lower-cases ASCII letters only, matching SQLite's lower().
func foldASCII(v string) string {
	b := []byte(strings.TrimSpace(v))
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func newMemoryID(prefix string) string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}
