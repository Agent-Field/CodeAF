package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// AskQuestion is the default Ask kind: a question with a ready answer.
const AskQuestion = "question"

// AskChannelCreate is a channel proposal ("Start #hiring for these 3
// threads?"). It is a question in the home chat: it is anchored on a thread
// the person recognizes, but it is not that thread's question.
const AskChannelCreate = "channel_create"

// HomeAsk reports an Ask kind that belongs to the home chat, not to the
// thread it is anchored on: it never makes the thread wait on you, never
// counts in its needs-you number and never folds into its Still open.
func HomeAsk(kind string) bool { return kind == AskChannelCreate }

// Ask is one question Afi put to the person on a Topic (the ASK-DESIGN
// component). It is shown once and never re-asked: after 24 h unanswered it
// ages into "Still open" (AgedAt) and may resurface at most once
// (ResurfacedAt). Answering closes it; so does its Topic closing.
type Ask struct {
	ID          string   `json:"id"`
	TopicID     string   `json:"topicId"`
	Scope       ab.Scope `json:"scope"`
	Kind        string   `json:"kind"`
	Question    string   `json:"question"`
	Options     []string `json:"options,omitempty"`
	Recommended string   `json:"recommended,omitempty"`
	// ClosesOn are the options that finish the case once chosen.
	ClosesOn     []string   `json:"closesOn,omitempty"`
	ActionType   string     `json:"actionType,omitempty"`
	DeadlineAt   *time.Time `json:"deadlineAt,omitempty"`
	OpenedAt     time.Time  `json:"openedAt"`
	ShownCount   int        `json:"shownCount"`
	LastShownAt  *time.Time `json:"lastShownAt,omitempty"`
	ResurfacedAt *time.Time `json:"resurfacedAt,omitempty"`
	AgedAt       *time.Time `json:"agedAt,omitempty"`
	AnsweredAt   *time.Time `json:"answeredAt,omitempty"`
	Answer       string     `json:"answer,omitempty"`
	ClosedAt     *time.Time `json:"closedAt,omitempty"`
}

// Open reports whether the Ask still waits for the person.
func (a Ask) Open() bool { return a.ClosedAt == nil && a.AnsweredAt == nil }

// DeriveState is the open state a Topic of kind should be in: waiting on
// you when an Ask is open or the next step is yours (YourStep) and due within
// the Lookahead; waiting on others when an @handle owes the next step;
// scheduled when the next step is due later and nobody owes anything now
// (a step of yours due on a later day included); otherwise active.
func DeriveState(kind ab.Kind, needsYou bool, next ab.Next, now time.Time) ab.TopicState {
	switch {
	case needsYou || YourStep(kind, next) && !Later(kind, next, now):
		return ab.StateWaitingYou
	case strings.HasPrefix(next.Owner, "@"):
		return ab.StateWaitingOthers
	case next.DueAt != nil && next.DueAt.After(now):
		return ab.StateScheduled
	}
	return ab.StateActive
}

// Appointment reports a next step of yours that happens at its time on a
// trip or a meeting (fly, give the talk): nothing waits on you before it,
// and once its time has passed it has happened.
func Appointment(kind ab.Kind, next ab.Next) bool {
	return next.Owner == ab.OwnerMe && next.DueAt != nil && (kind == ab.KindTravel || kind == ab.KindMeetingPrep)
}

// YourStep reports a next step that is yours and waits on you now: yours,
// and not an Appointment.
func YourStep(kind ab.Kind, next ab.Next) bool {
	return next.Owner == ab.OwnerMe && !Appointment(kind, next)
}

const askCols = `id, topic_id, scope, kind, question, options, recommended, action_type, deadline_at, opened_at,
 shown_count, last_shown_at, resurfaced_at, aged_at, answered_at, answer, closed_at, closes_on`

func scanAsk(r tpScanner) (Ask, error) {
	var a Ask
	var scope, options, closesOn string
	var deadline, opened, shown, resurfaced, aged, answered, closed int64
	err := r.Scan(&a.ID, &a.TopicID, &scope, &a.Kind, &a.Question, &options, &a.Recommended, &a.ActionType,
		&deadline, &opened, &a.ShownCount, &shown, &resurfaced, &aged, &answered, &a.Answer, &closed, &closesOn)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	a.Scope = ab.Scope(scope)
	a.DeadlineAt, a.OpenedAt, a.LastShownAt = fromMSP(deadline), fromMS(opened), fromMSP(shown)
	a.ResurfacedAt, a.AgedAt, a.AnsweredAt, a.ClosedAt = fromMSP(resurfaced), fromMSP(aged), fromMSP(answered), fromMSP(closed)
	if closesOn != "" {
		if err := tpUnjson(closesOn, &a.ClosesOn); err != nil {
			return a, err
		}
	}
	return a, tpUnjson(options, &a.Options)
}

func loadAsk(ctx context.Context, q tpQuerier, scope ab.Scope, id string) (Ask, error) {
	if !scope.Valid() {
		return Ask{}, ErrNotFound
	}
	return scanAsk(q.QueryRowContext(ctx, `SELECT `+askCols+` FROM asks WHERE id = ? AND scope = ?`, id, string(scope)))
}

// moveTopicState moves an open Topic to `to` through the state machine,
// logging it; the caller saves the row.
func moveTopicState(ctx context.Context, q tpQuerier, t *ab.Topic, to ab.TopicState, at time.Time, signal string) error {
	if t.State == to {
		return nil
	}
	next, err := ab.Transition(t.State, ab.Move{To: to})
	if err != nil {
		return err
	}
	if err := tpEvent(ctx, q, t.ID, at, ab.TopicEvent{Kind: ab.EventState, From: string(t.State), To: string(next), Signal: signal}); err != nil {
		return err
	}
	t.State = next
	return nil
}

// OpenAsk puts a question on an open Topic under the Topic's expected
// revision. The Topic moves to waiting_you.
func (s *Store) OpenAsk(ctx context.Context, scope ab.Scope, expectedRev int64, a Ask) (Ask, error) {
	if err := s.ensureAsks(ctx); err != nil {
		return Ask{}, err
	}
	a.Question = strings.TrimSpace(a.Question)
	if a.Question == "" {
		return Ask{}, errors.New("afibrain: an ask needs a question")
	}
	if a.Kind == "" {
		a.Kind = AskQuestion
	}
	err := s.write(ctx, func(tx *sql.Tx) error {
		t, err := tpLoad(ctx, tx, scope, a.TopicID)
		if err != nil {
			return err
		}
		if t.Rev != expectedRev {
			return ErrStale
		}
		if !t.State.Open() {
			return ErrTopicClosed
		}
		now := s.tpNow(ctx)
		a.ID, a.Scope, a.OpenedAt = tpNewID("ak_"), scope, now
		a.ShownCount, a.LastShownAt, a.ResurfacedAt, a.AgedAt, a.AnsweredAt, a.Answer, a.ClosedAt = 0, nil, nil, nil, nil, "", nil
		closesOn := ""
		if len(a.ClosesOn) > 0 {
			closesOn = tpJSON(a.ClosesOn)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO asks(id, topic_id, scope, kind, question, options, recommended,
 action_type, deadline_at, opened_at, closes_on) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			a.ID, a.TopicID, string(scope), a.Kind, a.Question, tpJSON(a.Options), a.Recommended, a.ActionType,
			msp(a.DeadlineAt), ms(now), closesOn); err != nil {
			return err
		}
		if err := tpEvent(ctx, tx, t.ID, now, ab.TopicEvent{Kind: ab.EventAskOpened, Note: a.ID}); err != nil {
			return err
		}
		if !HomeAsk(a.Kind) {
			if err := moveTopicState(ctx, tx, &t, ab.StateWaitingYou, now, ""); err != nil {
				return err
			}
		}
		prev := t.Rev
		t.Rev++
		t.UpdatedAt = now
		return tpSave(ctx, tx, t, prev)
	})
	if err != nil {
		return Ask{}, err
	}
	return a, nil
}

// AnswerAsk records the person's answer and closes the Ask; the Topic's
// state is recomputed (DeriveState) and its revision moves. An Ask already
// answered or closed refuses with ErrStale: the screen was out of date.
func (s *Store) AnswerAsk(ctx context.Context, scope ab.Scope, id, answer string) (Ask, error) {
	if err := s.ensureAsks(ctx); err != nil {
		return Ask{}, err
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return Ask{}, errors.New("afibrain: an answer is empty")
	}
	var out Ask
	err := s.write(ctx, func(tx *sql.Tx) error {
		a, err := loadAsk(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if !a.Open() {
			return ErrStale
		}
		now := s.tpNow(ctx)
		if _, err := tx.ExecContext(ctx, `UPDATE asks SET answered_at = ?, answer = ?, closed_at = ? WHERE id = ? AND scope = ?`,
			ms(now), answer, ms(now), id, string(scope)); err != nil {
			return err
		}
		t, err := tpLoad(ctx, tx, scope, a.TopicID)
		if err != nil {
			return err
		}
		if err := tpEvent(ctx, tx, t.ID, now, ab.TopicEvent{Kind: ab.EventAskAnswered, To: answer, Note: id}); err != nil {
			return err
		}
		if t.State.Open() {
			var open int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM asks WHERE topic_id = ? AND scope = ? AND closed_at = 0 AND kind != ?`, t.ID, string(scope), AskChannelCreate).Scan(&open); err != nil {
				return err
			}
			if err := moveTopicState(ctx, tx, &t, DeriveState(t.Kind, open > 0, t.Next, now), now, ""); err != nil {
				return err
			}
		}
		prev := t.Rev
		t.Rev++
		t.UpdatedAt = now
		if err := tpSave(ctx, tx, t, prev); err != nil {
			return err
		}
		out, err = loadAsk(ctx, tx, scope, id)
		return err
	})
	return out, err
}

// RecordShown notes that the Ask was put in front of the person.
func (s *Store) RecordShown(ctx context.Context, scope ab.Scope, id string) error {
	if err := s.ensureAsks(ctx); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := loadAsk(ctx, tx, scope, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE asks SET shown_count = shown_count + 1, last_shown_at = ? WHERE id = ? AND scope = ?`,
			ms(s.tpNow(ctx)), id, string(scope))
		return err
	})
}

// RecordResurfaced uses the Ask's one gentle resurfacing. A second call, or
// one on a closed Ask, is refused.
func (s *Store) RecordResurfaced(ctx context.Context, scope ab.Scope, id string) error {
	if err := s.ensureAsks(ctx); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		a, err := loadAsk(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if !a.Open() || a.ResurfacedAt != nil {
			return errors.New("afibrain: an ask resurfaces at most once, and only while open")
		}
		now := s.tpNow(ctx)
		if _, err := tx.ExecContext(ctx, `UPDATE asks SET resurfaced_at = ? WHERE id = ? AND scope = ?`, ms(now), id, string(scope)); err != nil {
			return err
		}
		return tpEvent(ctx, tx, a.TopicID, now, ab.TopicEvent{Kind: ab.EventResurfaced, Note: id})
	})
}

// MarkAged moves an open Ask into "Still open". It reports true only the
// first time.
func (s *Store) MarkAged(ctx context.Context, scope ab.Scope, id string) (bool, error) {
	if err := s.ensureAsks(ctx); err != nil {
		return false, err
	}
	var fresh bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		if _, err := loadAsk(ctx, tx, scope, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE asks SET aged_at = ? WHERE id = ? AND scope = ? AND aged_at = 0 AND closed_at = 0`,
			ms(s.tpNow(ctx)), id, string(scope))
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		fresh = n == 1
		return nil
	})
	return fresh, err
}

// GetAsk reads one Ask in scope.
func (s *Store) GetAsk(ctx context.Context, scope ab.Scope, id string) (Ask, error) {
	if err := s.ensureAsks(ctx); err != nil {
		return Ask{}, err
	}
	return loadAsk(ctx, s.db, scope, id)
}

// OpenAsks lists the scope's unanswered, unclosed Asks, oldest first.
func (s *Store) OpenAsks(ctx context.Context, scope ab.Scope) ([]Ask, error) {
	if !scope.Valid() {
		return nil, nil
	}
	return s.asks(ctx, `scope = ? AND closed_at = 0`, string(scope))
}

// AsksOf lists every Ask a Topic has had, oldest first.
func (s *Store) AsksOf(ctx context.Context, scope ab.Scope, topicID string) ([]Ask, error) {
	if _, err := tpLoad(ctx, s.db, scope, topicID); err != nil {
		return nil, err
	}
	return s.asks(ctx, `scope = ? AND topic_id = ?`, string(scope), topicID)
}

func (s *Store) asks(ctx context.Context, where string, args ...any) ([]Ask, error) {
	if err := s.ensureAsks(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+askCols+` FROM asks WHERE `+where+` ORDER BY opened_at, rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Ask
	for rows.Next() {
		a, err := scanAsk(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
