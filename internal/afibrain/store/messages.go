package store

// messages.go is the message area (afi.messages): thread replies, channel
// messages, per-person reactions, quotes, what a reaction means, and the
// typed acts people make on messages. A conversation is named by conv
// ("home" or "channel:<id>"); home's top-level messages are the desk's, so
// for them this area holds only what hangs off their ids.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// ErrNotYours refuses a change to someone else's message.
var ErrNotYours = errors.New("afibrain: you can only change your own messages")

// What a reaction on an Afi message teaches.
const (
	MeaningConfirm = "confirm"
	MeaningLess    = "less"
	MeaningNone    = "none"
)

// Page sizes of a conversation's top-level messages.
const (
	DefaultMessagePage = 50
	MaxMessagePage     = 200
)

// threadPeopleMax is how many distinct repliers a thread line names.
const threadPeopleMax = 5

// seedMeanings are the reaction meanings every scope starts with. They are
// rows, not rules: the person may change any of them.
var seedMeanings = []ReactionMeaning{
	{Emoji: "👍", Meaning: MeaningConfirm},
	{Emoji: "✅", Meaning: MeaningConfirm},
	{Emoji: "👎", Meaning: MeaningLess},
}

// Quote is the part of a message another one quotes. Start and End are
// offsets into the quoted message's text when the desk knows them.
type Quote struct {
	MessageID string `json:"messageId"`
	Text      string `json:"text"`
	Start     *int   `json:"start,omitempty"`
	End       *int   `json:"end,omitempty"`
	Author    string `json:"author,omitempty"`
}

// Message is one engine-held message. Author is "me", "afi" or an @handle.
type Message struct {
	ID        string     `json:"id"`
	Conv      string     `json:"conv"`
	ParentID  string     `json:"parentId,omitempty"`
	Author    string     `json:"author"`
	Text      string     `json:"text"`
	Quote     *Quote     `json:"quote,omitempty"`
	AlsoSent  bool       `json:"alsoSent,omitempty"`
	At        time.Time  `json:"at"`
	EditedAt  *time.Time `json:"editedAt,omitempty"`
	DeletedAt *time.Time `json:"deletedAt,omitempty"`
}

// ReactionGroup is one emoji on a message: who reacted, in first-reacted
// order, and whether you did.
type ReactionGroup struct {
	Emoji string   `json:"emoji"`
	By    []string `json:"by"`
	Mine  bool     `json:"mine"`
}

// ThreadLine is a message's thread: its reply count, the last reply's time
// and the distinct repliers, newest first, at most five.
type ThreadLine struct {
	Replies int       `json:"replies"`
	LastAt  time.Time `json:"lastAt"`
	People  []string  `json:"people"`
}

// MessageMeta is what hangs off one message.
type MessageMeta struct {
	Reactions []ReactionGroup `json:"reactions"`
	Thread    *ThreadLine     `json:"thread,omitempty"`
	Quote     *Quote          `json:"quote,omitempty"`
}

// ReactionMeaning is what one emoji on an Afi message teaches.
type ReactionMeaning struct {
	Emoji   string `json:"emoji"`
	Meaning string `json:"meaning"`
}

// MessageAct is one typed act a person made on a message (Kind "react").
type MessageAct struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Conv      string    `json:"conv"`
	MessageID string    `json:"messageId"`
	Emoji     string    `json:"emoji,omitempty"`
	Meaning   string    `json:"meaning,omitempty"`
	At        time.Time `json:"at"`
}

// ValidMeaning reports whether m is a reaction meaning.
func ValidMeaning(m string) bool {
	return m == MeaningConfirm || m == MeaningLess || m == MeaningNone
}

const messageCols = `id, conv, parent_id, author, text, quote, also_sent, at, edited_at, deleted_at`

func scanMessage(r tpScanner) (Message, error) {
	var m Message
	var quote string
	var also int
	var at, edited, deleted int64
	err := r.Scan(&m.ID, &m.Conv, &m.ParentID, &m.Author, &m.Text, &quote, &also, &at, &edited, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, err
	}
	if quote != "" {
		var q Quote
		if err := json.Unmarshal([]byte(quote), &q); err == nil {
			m.Quote = &q
		}
	}
	m.AlsoSent, m.At, m.EditedAt, m.DeletedAt = also != 0, fromMS(at), fromMSP(edited), fromMSP(deleted)
	return m, nil
}

func queryMessages(ctx context.Context, q tpQuerier, query string, args ...any) ([]Message, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func quoteJSON(q *Quote) string {
	if q == nil {
		return ""
	}
	raw, _ := json.Marshal(q)
	return string(raw)
}

func (s *Store) messagesIn(ctx context.Context, scope ab.Scope) error {
	if !scope.Valid() {
		return ab.ErrScopeWall
	}
	return s.ensureMessages(ctx)
}

// AppendMessage keeps one message. Its id ("m_…") and time are minted here;
// the parent is not checked (a home thread's root is the desk's).
func (s *Store) AppendMessage(ctx context.Context, scope ab.Scope, m Message) (Message, error) {
	if err := s.messagesIn(ctx, scope); err != nil {
		return Message{}, err
	}
	if strings.TrimSpace(m.Conv) == "" || strings.TrimSpace(m.Author) == "" {
		return Message{}, errors.New("afibrain: a message needs a conversation and an author")
	}
	m.ID, m.At, m.EditedAt, m.DeletedAt = tpNewID("m_"), s.tpNow(ctx), nil, nil
	also := 0
	if m.AlsoSent {
		also = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO afi_messages(id, scope, conv, parent_id, author, text, quote, also_sent, at)
 VALUES (?,?,?,?,?,?,?,?,?)`, m.ID, string(scope), m.Conv, m.ParentID, m.Author, m.Text, quoteJSON(m.Quote), also, ms(m.At))
	if err != nil {
		return Message{}, err
	}
	return m, nil
}

// GetMessage reads one engine-held message; ErrNotFound when it is not
// held (or is another scope's).
func (s *Store) GetMessage(ctx context.Context, scope ab.Scope, conv, id string) (Message, error) {
	if err := s.messagesIn(ctx, scope); err != nil {
		return Message{}, err
	}
	return scanMessage(s.db.QueryRowContext(ctx, `SELECT `+messageCols+` FROM afi_messages WHERE id = ? AND scope = ? AND conv = ?`, id, string(scope), conv))
}

// ConvMessages pages a conversation's top-level messages, oldest first: the
// newest limit of them before before (zero is now).
func (s *Store) ConvMessages(ctx context.Context, scope ab.Scope, conv string, before time.Time, limit int) ([]Message, error) {
	if err := s.messagesIn(ctx, scope); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = DefaultMessagePage
	}
	if limit > MaxMessagePage {
		limit = MaxMessagePage
	}
	q := `SELECT ` + messageCols + ` FROM afi_messages WHERE scope = ? AND conv = ? AND parent_id = ''`
	args := []any{string(scope), conv}
	if !before.IsZero() {
		q += ` AND at < ?`
		args = append(args, ms(before))
	}
	out, err := queryMessages(ctx, s.db, q+` ORDER BY at DESC, rowid DESC LIMIT ?`, append(args, limit)...)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, err
}

// Replies lists a message's thread replies, oldest first.
func (s *Store) Replies(ctx context.Context, scope ab.Scope, conv, parentID string) ([]Message, error) {
	if err := s.messagesIn(ctx, scope); err != nil {
		return nil, err
	}
	if parentID == "" {
		return nil, nil
	}
	return queryMessages(ctx, s.db, `SELECT `+messageCols+` FROM afi_messages WHERE scope = ? AND conv = ? AND parent_id = ? ORDER BY at, rowid`,
		string(scope), conv, parentID)
}

// changeMessage runs fn on a live message by its author: another's is
// ErrNotYours, a missing or deleted one ErrNotFound.
func (s *Store) changeMessage(ctx context.Context, scope ab.Scope, conv, id, by string, fn func(tx *sql.Tx, now int64) error) error {
	if err := s.messagesIn(ctx, scope); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		m, err := scanMessage(tx.QueryRowContext(ctx, `SELECT `+messageCols+` FROM afi_messages WHERE id = ? AND scope = ? AND conv = ?`, id, string(scope), conv))
		if err != nil {
			return err
		}
		if m.DeletedAt != nil {
			return ErrNotFound
		}
		if m.Author != by {
			return ErrNotYours
		}
		return fn(tx, ms(s.tpNow(ctx)))
	})
}

// EditMessage changes the text of one of by's messages.
func (s *Store) EditMessage(ctx context.Context, scope ab.Scope, conv, id, by, text string) (Message, error) {
	err := s.changeMessage(ctx, scope, conv, id, by, func(tx *sql.Tx, now int64) error {
		_, err := tx.ExecContext(ctx, `UPDATE afi_messages SET text = ?, edited_at = ? WHERE id = ?`, text, now, id)
		return err
	})
	if err != nil {
		return Message{}, err
	}
	return s.GetMessage(ctx, scope, conv, id)
}

// DeleteMessage empties one of by's messages; it keeps its place.
func (s *Store) DeleteMessage(ctx context.Context, scope ab.Scope, conv, id, by string) error {
	return s.changeMessage(ctx, scope, conv, id, by, func(tx *sql.Tx, now int64) error {
		_, err := tx.ExecContext(ctx, `UPDATE afi_messages SET text = '', quote = '', deleted_at = ? WHERE id = ?`, now, id)
		return err
	})
}

// React adds (on) or takes back by's emoji on a message. Adding it again
// keeps the first time. It answers the message's meta.
func (s *Store) React(ctx context.Context, scope ab.Scope, conv, messageID, emoji, by string, on bool) (MessageMeta, error) {
	if err := s.messagesIn(ctx, scope); err != nil {
		return MessageMeta{}, err
	}
	var err error
	if on {
		_, err = s.db.ExecContext(ctx, `INSERT INTO afi_reactions(scope, conv, message_id, emoji, who, at) VALUES (?,?,?,?,?,?)
 ON CONFLICT DO NOTHING`, string(scope), conv, messageID, emoji, by, ms(s.tpNow(ctx)))
	} else {
		_, err = s.db.ExecContext(ctx, `DELETE FROM afi_reactions WHERE scope = ? AND conv = ? AND message_id = ? AND emoji = ? AND who = ?`,
			string(scope), conv, messageID, emoji, by)
	}
	if err != nil {
		return MessageMeta{}, err
	}
	meta, err := s.MessagesMeta(ctx, scope, conv, []string{messageID})
	if err != nil {
		return MessageMeta{}, err
	}
	out, ok := meta[messageID]
	if !ok {
		out.Reactions = []ReactionGroup{}
	}
	return out, nil
}

// SetQuote records the quote a desk-held message carried.
func (s *Store) SetQuote(ctx context.Context, scope ab.Scope, conv, messageID string, q Quote) error {
	if err := s.messagesIn(ctx, scope); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO afi_quotes(scope, conv, message_id, quote) VALUES (?,?,?,?)
 ON CONFLICT(scope, conv, message_id) DO UPDATE SET quote = excluded.quote`, string(scope), conv, messageID, quoteJSON(&q))
	return err
}

// MessagesMeta reads what hangs off each id: reactions, a thread line and
// a quote. An id with none of them is absent.
func (s *Store) MessagesMeta(ctx context.Context, scope ab.Scope, conv string, ids []string) (map[string]MessageMeta, error) {
	if err := s.messagesIn(ctx, scope); err != nil {
		return nil, err
	}
	out := map[string]MessageMeta{}
	if len(ids) == 0 {
		return out, nil
	}
	in := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := []any{string(scope), conv}
	for _, id := range ids {
		args = append(args, id)
	}
	get := func(id string) MessageMeta {
		m, ok := out[id]
		if !ok {
			m.Reactions = []ReactionGroup{}
		}
		return m
	}
	// Reactions, grouped by emoji in the order each was first used.
	rows, err := s.db.QueryContext(ctx, `SELECT message_id, emoji, who FROM afi_reactions WHERE scope = ? AND conv = ? AND message_id IN (`+in+`) ORDER BY at, rowid`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, emoji, who string
		if err := rows.Scan(&id, &emoji, &who); err != nil {
			rows.Close()
			return nil, err
		}
		m := get(id)
		i := 0
		for i < len(m.Reactions) && m.Reactions[i].Emoji != emoji {
			i++
		}
		if i == len(m.Reactions) {
			m.Reactions = append(m.Reactions, ReactionGroup{Emoji: emoji, By: []string{}})
		}
		m.Reactions[i].By = append(m.Reactions[i].By, who)
		m.Reactions[i].Mine = m.Reactions[i].Mine || who == ab.AuthorMe
		out[id] = m
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Thread lines: live replies, newest first.
	rows, err = s.db.QueryContext(ctx, `SELECT parent_id, author, at FROM afi_messages WHERE scope = ? AND conv = ? AND parent_id IN (`+in+`) AND deleted_at = 0 ORDER BY at DESC, rowid DESC`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, author string
		var at int64
		if err := rows.Scan(&id, &author, &at); err != nil {
			rows.Close()
			return nil, err
		}
		m := get(id)
		if m.Thread == nil {
			m.Thread = &ThreadLine{LastAt: fromMS(at), People: []string{}}
		}
		m.Thread.Replies++
		if len(m.Thread.People) < threadPeopleMax && !hasString(m.Thread.People, author) {
			m.Thread.People = append(m.Thread.People, author)
		}
		out[id] = m
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Quotes: an engine-held message's own, else the one recorded for a
	// desk-held message.
	quotes := map[string]string{}
	for _, q := range []string{
		`SELECT message_id, quote FROM afi_quotes WHERE scope = ? AND conv = ? AND message_id IN (` + in + `)`,
		`SELECT id, quote FROM afi_messages WHERE scope = ? AND conv = ? AND id IN (` + in + `) AND quote != ''`,
	} {
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, raw string
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return nil, err
			}
			quotes[id] = raw
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	for id, raw := range quotes {
		var q Quote
		if err := json.Unmarshal([]byte(raw), &q); err != nil {
			continue
		}
		m := get(id)
		m.Quote = &q
		out[id] = m
	}
	return out, nil
}

func hasString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// meaningsSeeded remembers the scopes whose seed rows are in, per store.
var meaningsSeeded sync.Map // meaningsKey → struct{}

type meaningsKey struct {
	s     *Store
	scope ab.Scope
}

// seedMeaningsFor puts the seed rows in once; an edited row is never
// overwritten.
func (s *Store) seedMeaningsFor(ctx context.Context, scope ab.Scope) error {
	if err := s.messagesIn(ctx, scope); err != nil {
		return err
	}
	key := meaningsKey{s, scope}
	if _, ok := meaningsSeeded.Load(key); ok {
		return nil
	}
	err := s.write(ctx, func(tx *sql.Tx) error {
		for _, m := range seedMeanings {
			if _, err := tx.ExecContext(ctx, `INSERT INTO afi_reaction_meanings(scope, emoji, meaning) VALUES (?,?,?) ON CONFLICT DO NOTHING`,
				string(scope), m.Emoji, m.Meaning); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		meaningsSeeded.Store(key, struct{}{})
	}
	return err
}

// ReactionMeanings lists what each emoji teaches, seeds first.
func (s *Store) ReactionMeanings(ctx context.Context, scope ab.Scope) ([]ReactionMeaning, error) {
	if err := s.seedMeaningsFor(ctx, scope); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT emoji, meaning FROM afi_reaction_meanings WHERE scope = ? ORDER BY rowid`, string(scope))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReactionMeaning{}
	for rows.Next() {
		var m ReactionMeaning
		if err := rows.Scan(&m.Emoji, &m.Meaning); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ReactionMeaning is what one emoji teaches; an unlisted one teaches nothing.
func (s *Store) ReactionMeaning(ctx context.Context, scope ab.Scope, emoji string) (string, error) {
	if err := s.seedMeaningsFor(ctx, scope); err != nil {
		return "", err
	}
	var m string
	err := s.db.QueryRowContext(ctx, `SELECT meaning FROM afi_reaction_meanings WHERE scope = ? AND emoji = ?`, string(scope), emoji).Scan(&m)
	if errors.Is(err, sql.ErrNoRows) {
		return MeaningNone, nil
	}
	return m, err
}

// SetReactionMeaning sets what an emoji teaches and answers the whole list.
func (s *Store) SetReactionMeaning(ctx context.Context, scope ab.Scope, emoji, meaning string) ([]ReactionMeaning, error) {
	if !ValidMeaning(meaning) {
		return nil, fmt.Errorf("afibrain: a reaction means confirm, less or none, not %q", meaning)
	}
	if strings.TrimSpace(emoji) == "" {
		return nil, errors.New("afibrain: a reaction meaning needs an emoji")
	}
	if err := s.seedMeaningsFor(ctx, scope); err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO afi_reaction_meanings(scope, emoji, meaning) VALUES (?,?,?)
 ON CONFLICT(scope, emoji) DO UPDATE SET meaning = excluded.meaning`, string(scope), emoji, meaning); err != nil {
		return nil, err
	}
	return s.ReactionMeanings(ctx, scope)
}

// RecordMessageAct keeps one typed act on a message.
func (s *Store) RecordMessageAct(ctx context.Context, scope ab.Scope, a MessageAct) error {
	if err := s.messagesIn(ctx, scope); err != nil {
		return err
	}
	if a.Kind == "" || a.MessageID == "" {
		return errors.New("afibrain: a message act needs a kind and a message")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO afi_message_acts(id, scope, kind, conv, message_id, emoji, meaning, at) VALUES (?,?,?,?,?,?,?,?)`,
		tpNewID("ma_"), string(scope), a.Kind, a.Conv, a.MessageID, a.Emoji, a.Meaning, ms(s.tpNow(ctx)))
	return err
}

// MessageActs lists the scope's acts on messages, oldest first.
func (s *Store) MessageActs(ctx context.Context, scope ab.Scope) ([]MessageAct, error) {
	if err := s.messagesIn(ctx, scope); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, conv, message_id, emoji, meaning, at FROM afi_message_acts WHERE scope = ? ORDER BY at, rowid`, string(scope))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MessageAct
	for rows.Next() {
		var a MessageAct
		var at int64
		if err := rows.Scan(&a.ID, &a.Kind, &a.Conv, &a.MessageID, &a.Emoji, &a.Meaning, &at); err != nil {
			return nil, err
		}
		a.At = fromMS(at)
		out = append(out, a)
	}
	return out, rows.Err()
}
