package store

// home.go is the home chat: one ongoing conversation per scope
// (home_chats), its items (home_items) and at most one live thread row per
// thread (live_cards). A thread_row item is a reference, never a copy: the
// desk renders it from the live thread, so the chat never holds a stale fact.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Home item page sizes.
const (
	DefaultHomePage = 50
	MaxHomePage     = 200
)

// HomeChat is the scope's one home chat. SeenSeq/SeenAt are what the last
// "What's new?" covered.
type HomeChat struct {
	ID        string     `json:"id"`
	Scope     ab.Scope   `json:"scope"`
	SeenSeq   int64      `json:"seenSeq"`
	SeenAt    *time.Time `json:"seenAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

// HomeItem is one stored home chat entry. Type is message, thread_row, stub
// or rundown; TopicID is the thread a row (or stub) points at.
type HomeItem struct {
	Seq           int64     `json:"seq"`
	ChatID        string    `json:"chatId"`
	At            time.Time `json:"at"`
	Type          string    `json:"type"`
	Author        string    `json:"author"`
	Text          string    `json:"text,omitempty"`
	LeadIn        string    `json:"leadIn,omitempty"`
	TopicID       string    `json:"topicId,omitempty"`
	QuotedTopicID string    `json:"quotedTopicId,omitempty"`
	Group         string    `json:"group,omitempty"`
}

// LiveCard is a thread's live row in a chat. Discussed is set once the
// person quoted the thread or Afi answered about it there.
type LiveCard struct {
	TopicID   string `json:"topicId"`
	Seq       int64  `json:"seq"`
	Discussed bool   `json:"discussed"`
}

// homeStub is the type an anchored row becomes when its thread moves down.
const homeStub = "stub"

const homeItemCols = `seq, chat_id, at, type, author, text, lead_in, topic_id, quoted_topic_id, grp`

// HomeChat returns the scope's home chat, making it on first use.
func (s *Store) HomeChat(ctx context.Context, scope ab.Scope) (HomeChat, error) {
	if !scope.Valid() {
		return HomeChat{}, ab.ErrScopeWall
	}
	if err := s.ensureHome(ctx); err != nil {
		return HomeChat{}, err
	}
	if out, err := homeChatRow(ctx, s.db, scope); !errors.Is(err, ErrNotFound) {
		return out, err
	}
	var out HomeChat
	err := s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO home_chats(id, scope, owner, created_at) VALUES (?,?,'',?)
 ON CONFLICT(scope, owner) DO NOTHING`, tpNewID("hc_"), string(scope), ms(s.now())); err != nil {
			return err
		}
		var err error
		out, err = homeChatRow(ctx, tx, scope)
		return err
	})
	return out, err
}

func homeChatRow(ctx context.Context, q tpQuerier, scope ab.Scope) (HomeChat, error) {
	out := HomeChat{Scope: scope}
	var seen, created int64
	err := q.QueryRowContext(ctx, `SELECT id, seen_seq, seen_at, created_at FROM home_chats WHERE scope = ? AND owner = ''`, string(scope)).
		Scan(&out.ID, &out.SeenSeq, &seen, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return HomeChat{}, ErrNotFound
	}
	out.SeenAt, out.CreatedAt = fromMSP(seen), fromMS(created)
	return out, err
}

// homeChatIn refuses a chat outside scope with ErrNotFound.
func homeChatIn(ctx context.Context, q tpQuerier, scope ab.Scope, chatID string) error {
	if !scope.Valid() {
		return ErrNotFound
	}
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM home_chats WHERE id = ? AND scope = ?`, chatID, string(scope)).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func homeInsert(ctx context.Context, q tpQuerier, chatID string, it HomeItem) (HomeItem, error) {
	if it.Type == "" {
		return HomeItem{}, errors.New("afibrain: a home item needs a type")
	}
	if it.Author != "" && it.Author != ab.AuthorAfi && it.Author != ab.AuthorMe {
		return HomeItem{}, fmt.Errorf("afibrain: unknown home item author %q", it.Author)
	}
	it.ChatID = chatID
	res, err := q.ExecContext(ctx, `INSERT INTO home_items(chat_id, at, type, author, text, lead_in, topic_id, quoted_topic_id, grp)
 VALUES (?,?,?,?,?,?,?,?,?)`, chatID, ms(it.At), it.Type, it.Author, it.Text, it.LeadIn, it.TopicID, it.QuotedTopicID, it.Group)
	if err != nil {
		return HomeItem{}, err
	}
	it.Seq, err = res.LastInsertId()
	return it, err
}

// AppendHomeItem adds one item to the chat. A zero At is the write time.
func (s *Store) AppendHomeItem(ctx context.Context, scope ab.Scope, chatID string, it HomeItem) (HomeItem, error) {
	if err := s.ensureHome(ctx); err != nil {
		return HomeItem{}, err
	}
	var out HomeItem
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := homeChatIn(ctx, tx, scope, chatID); err != nil {
			return err
		}
		if it.At.IsZero() {
			it.At = s.tpNow(ctx)
		}
		var err error
		out, err = homeInsert(ctx, tx, chatID, it)
		return err
	})
	return out, err
}

// HomeItems pages the chat by seq, oldest first: after > 0 is the page after
// that seq, before > 0 the page just before it, neither the newest page.
func (s *Store) HomeItems(ctx context.Context, scope ab.Scope, chatID string, after, before int64, limit int) ([]HomeItem, error) {
	if err := s.ensureHome(ctx); err != nil {
		return nil, err
	}
	if err := homeChatIn(ctx, s.db, scope, chatID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = DefaultHomePage
	}
	if limit > MaxHomePage {
		limit = MaxHomePage
	}
	q := `SELECT ` + homeItemCols + ` FROM home_items WHERE chat_id = ? AND chat_id IN (SELECT id FROM home_chats WHERE scope = ?)`
	args := []any{chatID, string(scope)}
	asc := after > 0
	switch {
	case after > 0:
		q += ` AND seq > ? ORDER BY seq LIMIT ?`
		args = append(args, after, limit)
	case before > 0:
		q += ` AND seq < ? ORDER BY seq DESC LIMIT ?`
		args = append(args, before, limit)
	default:
		q += ` ORDER BY seq DESC LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HomeItem
	for rows.Next() {
		var it HomeItem
		var at int64
		if err := rows.Scan(&it.Seq, &it.ChatID, &at, &it.Type, &it.Author, &it.Text, &it.LeadIn, &it.TopicID, &it.QuotedTopicID, &it.Group); err != nil {
			return nil, err
		}
		it.At = fromMS(at)
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !asc {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

func homeStubItem(ctx context.Context, q tpQuerier, chatID string, seq int64, text string) error {
	res, err := q.ExecContext(ctx, `UPDATE home_items SET type = ?, text = ?, lead_in = '', grp = '' WHERE chat_id = ? AND seq = ? AND type IN ('thread_row', ?)`,
		homeStub, text, chatID, seq, homeStub)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return nil
}

// StubItem turns a thread row into a stub in place ("#travel · moved down"); it
// keeps its thread so the stub can still open it.
func (s *Store) StubItem(ctx context.Context, scope ab.Scope, chatID string, seq int64, text string) error {
	if err := s.ensureHome(ctx); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := homeChatIn(ctx, tx, scope, chatID); err != nil {
			return err
		}
		return homeStubItem(ctx, tx, chatID, seq, text)
	})
}

func homeLiveCard(ctx context.Context, q tpQuerier, chatID, topicID string) (LiveCard, error) {
	c := LiveCard{TopicID: topicID}
	var discussed int
	err := q.QueryRowContext(ctx, `SELECT item_seq, discussed FROM live_cards WHERE chat_id = ? AND topic_id = ?`, chatID, topicID).Scan(&c.Seq, &discussed)
	if errors.Is(err, sql.ErrNoRows) {
		return LiveCard{}, ErrNotFound
	}
	c.Discussed = discussed != 0
	return c, err
}

// LiveCard reads the thread's live row in the chat; ErrNotFound when it has
// none (or the chat is outside scope).
func (s *Store) LiveCard(ctx context.Context, scope ab.Scope, chatID, topicID string) (LiveCard, error) {
	if err := homeChatIn(ctx, s.db, scope, chatID); err != nil {
		return LiveCard{}, err
	}
	return homeLiveCard(ctx, s.db, chatID, topicID)
}

func homeSetLiveCard(ctx context.Context, q tpQuerier, chatID, topicID string, seq int64, discussed bool) error {
	_, err := q.ExecContext(ctx, `INSERT INTO live_cards(chat_id, topic_id, item_seq, discussed) VALUES (?,?,?,?)
 ON CONFLICT(chat_id, topic_id) DO UPDATE SET
   item_seq = CASE WHEN excluded.item_seq > 0 THEN excluded.item_seq ELSE live_cards.item_seq END,
   discussed = MAX(live_cards.discussed, excluded.discussed)`, chatID, topicID, seq, tpBool(discussed))
	return err
}

// SetLiveCard points the thread's live row at seq (0 keeps the current row)
// and marks it discussed; discussed never goes back.
func (s *Store) SetLiveCard(ctx context.Context, scope ab.Scope, chatID, topicID string, seq int64, discussed bool) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := homeChatIn(ctx, tx, scope, chatID); err != nil {
			return err
		}
		if _, err := tpLoad(ctx, tx, scope, topicID); err != nil {
			return err
		}
		return homeSetLiveCard(ctx, tx, chatID, topicID, seq, discussed)
	})
}

// AnchorThreadRow re-anchors a thread's live row in one transaction: the
// row at stubSeq (the live row the caller planned against, 0 for none)
// becomes a stub reading stubText, the new item is appended, and the live
// card points at it. A plan made against a live row that has since moved is
// refused with ErrStale, so a thread never has two live rows.
func (s *Store) AnchorThreadRow(ctx context.Context, scope ab.Scope, chatID string, stubSeq int64, stubText string, it HomeItem) (HomeItem, error) {
	if it.TopicID == "" {
		return HomeItem{}, errors.New("afibrain: a thread row needs a thread")
	}
	if err := s.ensureHome(ctx); err != nil {
		return HomeItem{}, err
	}
	var out HomeItem
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := homeChatIn(ctx, tx, scope, chatID); err != nil {
			return err
		}
		if _, err := tpLoad(ctx, tx, scope, it.TopicID); err != nil {
			return err
		}
		cur, err := homeLiveCard(ctx, tx, chatID, it.TopicID)
		switch {
		case errors.Is(err, ErrNotFound):
			cur = LiveCard{}
		case err != nil:
			return err
		}
		if cur.Seq != stubSeq {
			return ErrStale
		}
		if stubSeq > 0 {
			if err := homeStubItem(ctx, tx, chatID, stubSeq, stubText); err != nil {
				return err
			}
		}
		if it.At.IsZero() {
			it.At = s.tpNow(ctx)
		}
		if out, err = homeInsert(ctx, tx, chatID, it); err != nil {
			return err
		}
		return homeSetLiveCard(ctx, tx, chatID, it.TopicID, out.Seq, false)
	})
	return out, err
}

// SetHomeSeen records what "What's new?" covered: up to seq, as of at. It
// only moves forward.
func (s *Store) SetHomeSeen(ctx context.Context, scope ab.Scope, chatID string, seq int64, at time.Time) error {
	if err := s.ensureHome(ctx); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := homeChatIn(ctx, tx, scope, chatID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE home_chats SET seen_seq = MAX(seen_seq, ?), seen_at = MAX(seen_at, ?) WHERE id = ? AND scope = ?`,
			seq, ms(at), chatID, string(scope))
		return err
	})
}
