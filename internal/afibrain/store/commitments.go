package store

// commitments.go is the commitments ledger: promises both ways, with due
// dates. An open promise is one row per (by, to, what): saying it again moves
// its due date. Every change to a row the person sees takes the revision
// last read.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/afibrain"
)

// Commitment statuses.
const (
	CommitmentOpen     = "open"
	CommitmentDone     = "done"
	CommitmentBroken   = "broken"
	CommitmentReleased = "released"
)

// Commitment is one promise: By (me|@handle) owes To (me|@handle) What.
type Commitment struct {
	ID           string         `json:"id"`
	Scope        afibrain.Scope `json:"scope"`
	By           string         `json:"by"`
	To           string         `json:"to"`
	What         string         `json:"what"`
	DueAt        *time.Time     `json:"dueAt,omitempty"`
	Status       string         `json:"status"`
	SourceSignal string         `json:"sourceSignal,omitempty"`
	TopicID      string         `json:"topicId,omitempty"`
	CreatedAt    time.Time      `json:"createdAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
	Rev          int64          `json:"rev"`
	// SourceSubject is the source signal's subject line, when it has one.
	SourceSubject string `json:"sourceSubject,omitempty"`
}

// CommitmentInput is a promise extracted at triage or said by the person.
type CommitmentInput struct {
	By      string
	To      string
	What    string
	DueAt   *time.Time
	Signal  string
	TopicID string
}

// CommitmentPatch changes a commitment; empty fields stay as they are.
type CommitmentPatch struct {
	Status string
	DueAt  *time.Time
	What   string
}

// CommitmentFilter narrows OpenCommitments; By/To compare case-insensitively.
type CommitmentFilter struct {
	By string
	To string
}

func validCommitmentStatus(s string) bool {
	switch s {
	case CommitmentOpen, CommitmentDone, CommitmentBroken, CommitmentReleased:
		return true
	}
	return false
}

// AddCommitment records a promise. The same open (by, to, what) — what
// compared without case, spacing or end punctuation — updates that row's due
// date instead of adding another.
func (s *Store) AddCommitment(ctx context.Context, scope afibrain.Scope, in CommitmentInput) (Commitment, error) {
	if !scope.Valid() {
		return Commitment{}, afibrain.ErrScopeWall
	}
	in.By, in.To, in.What = strings.TrimSpace(in.By), strings.TrimSpace(in.To), strings.TrimSpace(in.What)
	if in.By == "" || in.To == "" || in.What == "" {
		return Commitment{}, errors.New("afibrain: a commitment needs who, to whom and what")
	}
	now := s.now()
	var out Commitment
	err := s.write(ctx, func(tx *sql.Tx) error {
		open, err := queryCommitments(ctx, tx, selectCommitment+` WHERE c.scope = ? AND c.status = ? AND lower(c.by_ref) = ? AND lower(c.to_ref) = ?`,
			string(scope), CommitmentOpen, foldASCII(in.By), foldASCII(in.To))
		if err != nil {
			return err
		}
		key := normalizeWhat(in.What)
		for _, c := range open {
			if normalizeWhat(c.What) != key {
				continue
			}
			if in.DueAt != nil && (c.DueAt == nil || !c.DueAt.Equal(*in.DueAt)) {
				if _, err := tx.ExecContext(ctx, `UPDATE commitments SET due_at = ?, updated_at = ?, rev = rev + 1 WHERE id = ? AND scope = ?`, msp(in.DueAt), ms(now), c.ID, string(scope)); err != nil {
					return err
				}
			}
			out, err = commitmentByID(ctx, tx, scope, c.ID)
			return err
		}
		id := newMemoryID("cmt")
		if _, err := tx.ExecContext(ctx, `INSERT INTO commitments (id, scope, by_ref, to_ref, what, due_at, status, source_signal, topic_id, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`, id, string(scope), in.By, in.To, in.What, msp(in.DueAt), CommitmentOpen, in.Signal, in.TopicID, ms(now), ms(now)); err != nil {
			return err
		}
		out, err = commitmentByID(ctx, tx, scope, id)
		return err
	})
	return out, err
}

// UpdateCommitment applies patch against expectedRev; a stale revision is
// refused with ErrStale.
func (s *Store) UpdateCommitment(ctx context.Context, scope afibrain.Scope, id string, expectedRev int64, patch CommitmentPatch) (Commitment, error) {
	if patch.Status != "" && !validCommitmentStatus(patch.Status) {
		return Commitment{}, fmt.Errorf("afibrain: unknown commitment status %q", patch.Status)
	}
	now := s.now()
	var out Commitment
	err := s.write(ctx, func(tx *sql.Tx) error {
		cur, err := commitmentByID(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if cur.Rev != expectedRev {
			return ErrStale
		}
		status, what, due := cur.Status, cur.What, cur.DueAt
		if patch.Status != "" {
			status = patch.Status
		}
		if w := strings.TrimSpace(patch.What); w != "" {
			what = w
		}
		if patch.DueAt != nil {
			due = patch.DueAt
		}
		res, err := tx.ExecContext(ctx, `UPDATE commitments SET status = ?, what = ?, due_at = ?, updated_at = ?, rev = rev + 1
			WHERE id = ? AND scope = ? AND rev = ?`, status, what, msp(due), ms(now), id, string(scope), expectedRev)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrStale
		}
		out, err = commitmentByID(ctx, tx, scope, id)
		return err
	})
	return out, err
}

// CommitmentByID reads one commitment in scope.
func (s *Store) CommitmentByID(ctx context.Context, scope afibrain.Scope, id string) (Commitment, error) {
	return commitmentByID(ctx, s.db, scope, id)
}

// DueBetween lists open commitments due in [from, to), soonest first.
func (s *Store) DueBetween(ctx context.Context, scope afibrain.Scope, from, to time.Time) ([]Commitment, error) {
	return queryCommitments(ctx, s.db, selectCommitment+` WHERE c.scope = ? AND c.status = ? AND c.due_at <> 0 AND c.due_at >= ? AND c.due_at < ?
		ORDER BY c.due_at, c.id`, string(scope), CommitmentOpen, ms(from), ms(to))
}

// OpenCommitments lists open commitments in scope, soonest due first (no due
// date last).
func (s *Store) OpenCommitments(ctx context.Context, scope afibrain.Scope, filter CommitmentFilter) ([]Commitment, error) {
	q := selectCommitment + ` WHERE c.scope = ? AND c.status = ?`
	args := []any{string(scope), CommitmentOpen}
	if v := foldASCII(filter.By); v != "" {
		q += ` AND lower(c.by_ref) = ?`
		args = append(args, v)
	}
	if v := foldASCII(filter.To); v != "" {
		q += ` AND lower(c.to_ref) = ?`
		args = append(args, v)
	}
	return queryCommitments(ctx, s.db, q+` ORDER BY c.due_at = 0, c.due_at, c.created_at, c.id`, args...)
}

const selectCommitment = `SELECT c.id, c.scope, c.by_ref, c.to_ref, c.what, c.due_at, c.status, c.source_signal, c.topic_id,
	c.created_at, c.updated_at, c.rev, COALESCE(sg.subject, '')
	FROM commitments c LEFT JOIN signals sg ON sg.id = c.source_signal AND sg.scope = c.scope`

func scanCommitment(r rowScanner) (Commitment, error) {
	var c Commitment
	var scope string
	var due, created, updated int64
	err := r.Scan(&c.ID, &scope, &c.By, &c.To, &c.What, &due, &c.Status, &c.SourceSignal, &c.TopicID, &created, &updated, &c.Rev, &c.SourceSubject)
	if errors.Is(err, sql.ErrNoRows) {
		return Commitment{}, ErrNotFound
	}
	if err != nil {
		return Commitment{}, err
	}
	c.Scope = afibrain.Scope(scope)
	c.DueAt = fromMSP(due)
	c.CreatedAt, c.UpdatedAt = fromMS(created), fromMS(updated)
	return c, nil
}

func commitmentByID(ctx context.Context, q queryer, scope afibrain.Scope, id string) (Commitment, error) {
	if !scope.Valid() {
		return Commitment{}, ErrNotFound
	}
	return scanCommitment(q.QueryRowContext(ctx, selectCommitment+` WHERE c.id = ? AND c.scope = ?`, id, string(scope)))
}

func queryCommitments(ctx context.Context, q queryer, query string, args ...any) ([]Commitment, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Commitment
	for rows.Next() {
		c, err := scanCommitment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// normalizeWhat folds case, collapses spacing and drops end punctuation, so
// "Send the pricing spec." and "send  the pricing spec" are one promise.
func normalizeWhat(what string) string {
	fields := strings.Fields(strings.ToLower(what))
	out := strings.Join(fields, " ")
	return strings.TrimRightFunc(out, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) })
}
