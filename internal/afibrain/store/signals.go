package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// signalColumns is the read order for scanSignal.
const signalColumns = `id, source, external_id, version, scope, owner, occurred_at, received_at,
  thread_key, subject, body, actors, links, headers`

// storedIdem is the unique key a signal is stored under: the signal's own
// IdemKey salted with its scope, so the same source event fetched into two
// spaces is two rows and a replay never returns another space's row.
func storedIdem(scope ab.Scope, sig ab.Signal) string {
	h := sha256.Sum256([]byte(string(scope) + "\x00" + sig.IdemKey()))
	return hex.EncodeToString(h[:])
}

// signalID is deterministic from the stored key, so a replayed day yields the
// same ids (cassettes key on them).
func signalID(idem string) string { return "sig_" + idem[:24] }

// InsertSignal stores one signal in the episodic log. It is idempotent on the
// signal's IdemKey within its scope: a replay returns the existing row and
// inserted=false. The body is redacted and capped to MaxSignalBody before it
// is written.
func (s *Store) InsertSignal(ctx context.Context, sig ab.Signal) (ab.Signal, bool, error) {
	var out ab.Signal
	var inserted bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		var err error
		out, inserted, err = s.insertSignal(ctx, tx, sig)
		return err
	})
	return out, inserted, err
}

func (s *Store) insertSignal(ctx context.Context, tx *sql.Tx, sig ab.Signal) (ab.Signal, bool, error) {
	if !sig.Scope.Valid() {
		return ab.Signal{}, false, errors.New("afibrain: a signal needs a scope")
	}
	sig.Source, sig.ExternalID = strings.TrimSpace(sig.Source), strings.TrimSpace(sig.ExternalID)
	if sig.Source == "" || sig.ExternalID == "" {
		return ab.Signal{}, false, errors.New("afibrain: a signal needs a source and an external id")
	}
	idem := storedIdem(sig.Scope, sig)
	existing, err := scanSignal(tx.QueryRowContext(ctx, `SELECT `+signalColumns+` FROM signals WHERE idem_key = ? AND scope = ?`, idem, string(sig.Scope)))
	switch {
	case err == nil:
		return existing, false, nil
	case !errors.Is(err, ErrNotFound):
		return ab.Signal{}, false, err
	}
	sig.ID = signalID(idem)
	if sig.ReceivedAt.IsZero() {
		sig.ReceivedAt = s.now().UTC()
	}
	if sig.OccurredAt.IsZero() {
		sig.OccurredAt = sig.ReceivedAt
	}
	sig.OccurredAt, sig.ReceivedAt = fromMS(ms(sig.OccurredAt)), fromMS(ms(sig.ReceivedAt))
	sig.Body = capBytes(Redact(sig.Body), ab.MaxSignalBody)
	sig.Subject = Redact(sig.Subject)
	if len(sig.Headers) > 0 {
		headers := make(map[string]string, len(sig.Headers))
		for k, v := range sig.Headers {
			headers[k] = Redact(v)
		}
		sig.Headers = headers
	}
	actors, links, headers, err := signalJSON(sig)
	if err != nil {
		return ab.Signal{}, false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO signals (id, idem_key, source, external_id, version, scope, owner,
  occurred_at, received_at, thread_key, subject, body, actors, links, headers)
  VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		sig.ID, idem, sig.Source, sig.ExternalID, sig.Version, string(sig.Scope), sig.Owner,
		ms(sig.OccurredAt), ms(sig.ReceivedAt), sig.ThreadKey, sig.Subject, sig.Body, actors, links, headers)
	if err != nil {
		return ab.Signal{}, false, fmt.Errorf("afibrain: store signal: %w", err)
	}
	return sig, true, nil
}

func signalJSON(sig ab.Signal) (actors, links, headers string, err error) {
	enc := func(v any, empty string) (string, error) {
		b, err := json.Marshal(v)
		if err != nil || string(b) == "null" {
			return empty, err
		}
		return string(b), nil
	}
	if actors, err = enc(sig.Actors, "[]"); err != nil {
		return
	}
	if links, err = enc(sig.Links, "[]"); err != nil {
		return
	}
	headers, err = enc(sig.Headers, "{}")
	return
}

type rowScanner interface{ Scan(dest ...any) error }

func scanSignal(row rowScanner) (ab.Signal, error) {
	var sig ab.Signal
	var scope, actors, links, headers string
	var occurred, received int64
	err := row.Scan(&sig.ID, &sig.Source, &sig.ExternalID, &sig.Version, &scope, &sig.Owner, &occurred, &received,
		&sig.ThreadKey, &sig.Subject, &sig.Body, &actors, &links, &headers)
	if errors.Is(err, sql.ErrNoRows) {
		return ab.Signal{}, ErrNotFound
	}
	if err != nil {
		return ab.Signal{}, err
	}
	sig.Scope = ab.Scope(scope)
	sig.OccurredAt, sig.ReceivedAt = fromMS(occurred), fromMS(received)
	if err := json.Unmarshal([]byte(actors), &sig.Actors); err != nil {
		return ab.Signal{}, err
	}
	if err := json.Unmarshal([]byte(links), &sig.Links); err != nil {
		return ab.Signal{}, err
	}
	if err := json.Unmarshal([]byte(headers), &sig.Headers); err != nil {
		return ab.Signal{}, err
	}
	return sig, nil
}

// GetSignal reads one signal. A signal in another scope reads as ErrNotFound.
func (s *Store) GetSignal(ctx context.Context, scope ab.Scope, id string) (ab.Signal, error) {
	return scanSignal(s.db.QueryRowContext(ctx, `SELECT `+signalColumns+` FROM signals WHERE id = ? AND scope = ?`, id, string(scope)))
}

// SetSignalTriage records triage's disposed result on a signal and the Topic
// it was linked to ("" for none).
func (s *Store) SetSignalTriage(ctx context.Context, scope ab.Scope, id string, triage json.RawMessage, topicID string) error {
	if len(triage) > 0 && !json.Valid(triage) {
		return errors.New("afibrain: triage result is not JSON")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE signals SET triage = ?, topic_id = ? WHERE id = ? AND scope = ?`,
			string(triage), topicID, id, string(scope))
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			if err == nil {
				err = ErrNotFound
			}
			return err
		}
		return nil
	})
}

// SignalTriage reads the triage result and linked Topic of one signal.
func (s *Store) SignalTriage(ctx context.Context, scope ab.Scope, id string) (json.RawMessage, string, error) {
	var raw, topic string
	err := s.db.QueryRowContext(ctx, `SELECT triage, topic_id FROM signals WHERE id = ? AND scope = ?`, id, string(scope)).Scan(&raw, &topic)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	if raw == "" {
		return nil, topic, nil
	}
	return json.RawMessage(raw), topic, nil
}

// SignalsByThread lists a thread's signals in the scope, oldest first.
func (s *Store) SignalsByThread(ctx context.Context, scope ab.Scope, threadKey string) ([]ab.Signal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+signalColumns+` FROM signals
  WHERE scope = ? AND thread_key = ? AND thread_key <> '' ORDER BY occurred_at, received_at, id`, string(scope), threadKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ab.Signal
	for rows.Next() {
		sig, err := scanSignal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sig)
	}
	return out, rows.Err()
}

// Cursor is a source's stored poll cursor in a scope, or "".
func (s *Store) Cursor(ctx context.Context, source string, scope ab.Scope) (string, error) {
	var c string
	err := s.db.QueryRowContext(ctx, `SELECT cursor FROM cursors WHERE source = ? AND scope = ?`, strings.TrimSpace(source), string(scope)).Scan(&c)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return c, err
}

// SetCursor stores a source's poll cursor. Pollers use IngestBatch instead so
// the cursor never runs ahead of the signals it covers.
func (s *Store) SetCursor(ctx context.Context, source string, scope ab.Scope, cursor string) error {
	return s.write(ctx, func(tx *sql.Tx) error { return s.setCursor(ctx, tx, source, scope, cursor) })
}

func (s *Store) setCursor(ctx context.Context, tx *sql.Tx, source string, scope ab.Scope, cursor string) error {
	source = strings.TrimSpace(source)
	if !scope.Valid() || source == "" {
		return errors.New("afibrain: a cursor needs a source and a scope")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO cursors (source, scope, cursor, updated_at) VALUES (?,?,?,?)
  ON CONFLICT(source, scope) DO UPDATE SET cursor = excluded.cursor, updated_at = excluded.updated_at`,
		source, string(scope), cursor, ms(s.now()))
	return err
}

// IngestBatch stores one poll's signals and advances the source's cursor in a
// single transaction: either every signal and the new cursor commit, or
// nothing does and the next poll starts from the old cursor. The host stamps
// scope here; a signal already carrying another scope, or from another
// source, refuses the whole batch. It returns the newly inserted signals
// (replays are skipped).
func (s *Store) IngestBatch(ctx context.Context, scope ab.Scope, source string, signals []ab.Signal, nextCursor string) ([]ab.Signal, error) {
	source = strings.TrimSpace(source)
	if !scope.Valid() || source == "" {
		return nil, errors.New("afibrain: a batch needs a scope and a source")
	}
	var fresh []ab.Signal
	err := s.write(ctx, func(tx *sql.Tx) error {
		fresh = fresh[:0]
		for _, sig := range signals {
			if sig.Scope != "" && sig.Scope != scope {
				return ab.ErrScopeWall
			}
			if sig.Source = strings.TrimSpace(sig.Source); sig.Source == "" {
				sig.Source = source
			}
			if sig.Source != source {
				return fmt.Errorf("afibrain: a %s signal in a %s batch", sig.Source, source)
			}
			sig.Scope = scope
			stored, inserted, err := s.insertSignal(ctx, tx, sig)
			if err != nil {
				return err
			}
			if inserted {
				fresh = append(fresh, stored)
			}
		}
		return s.setCursor(ctx, tx, source, scope, nextCursor)
	})
	if err != nil {
		return nil, err
	}
	return fresh, nil
}
