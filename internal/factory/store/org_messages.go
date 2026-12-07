package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const orgMessagesSchema = `
CREATE TABLE IF NOT EXISTS org_direct_messages (
	id TEXT PRIMARY KEY,
	first TEXT NOT NULL,
	second TEXT NOT NULL,
	position INTEGER NOT NULL,
	doc TEXT NOT NULL,
	UNIQUE (first, second, position)
);
CREATE TABLE IF NOT EXISTS org_message_mentions (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	recipient TEXT NOT NULL,
	message_id TEXT NOT NULL,
	sender TEXT NOT NULL,
	UNIQUE (recipient, message_id)
);
CREATE INDEX IF NOT EXISTS org_message_mentions_inbox ON org_message_mentions (recipient, seq);
`

func directPair(a, b string) (string, string) {
	if a > b {
		return b, a
	}
	return a, b
}

type directThreadQuery interface {
	QueryRow(string, ...any) *sql.Row
}

func directRevision(db directThreadQuery, a, b string) (int, error) {
	var revision int
	err := db.QueryRow(`SELECT COALESCE(MAX(position), 0) FROM org_direct_messages WHERE first = ? AND second = ?`, a, b).Scan(&revision)
	return revision, err
}

func (st *Store) SendOrgDirectMessage(expected int, msg factory.OrgDirectMessage) error {
	a, b := directPair(msg.Sender, msg.Recipient)
	return st.wsTx(func(tx *sql.Tx) error {
		current, err := directRevision(tx, a, b)
		if err != nil {
			return err
		}
		if current != expected {
			return ErrPartStale
		}
		doc, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO org_direct_messages (id, first, second, position, doc) VALUES (?, ?, ?, ?, ?)`, msg.ID, a, b, current+1, doc)
		if err != nil {
			return err
		}
		for _, recipient := range msg.Mentions {
			if _, err := tx.Exec(`INSERT INTO org_message_mentions (recipient, message_id, sender) VALUES (?, ?, ?)`, recipient, msg.ID, msg.Sender); err != nil {
				return err
			}
		}
		return nil
	})
}

const orgMessagePage = 50

func (st *Store) OrgDirectThread(viewer, peer string, after int) (factory.OrgDirectThread, error) {
	out := factory.OrgDirectThread{Peer: peer, Messages: []factory.OrgDirectMessage{}}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	a, b := directPair(viewer, peer)
	out.Revision, err = directRevision(db, a, b)
	if err != nil {
		return out, err
	}
	rows, err := db.Query(`SELECT doc FROM org_direct_messages
		WHERE first = ? AND second = ? AND position > ? AND position <= ?
		ORDER BY position LIMIT ?`, a, b, after, out.Revision, orgMessagePage+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Messages) == orgMessagePage {
			out.NextCursor = after + orgMessagePage
			break
		}
		var doc []byte
		var msg factory.OrgDirectMessage
		if err := rows.Scan(&doc); err != nil {
			return out, err
		}
		if err := json.Unmarshal(doc, &msg); err != nil {
			return out, err
		}
		out.Messages = append(out.Messages, msg)
	}
	return out, rows.Err()
}

func (st *Store) OrgMentionInbox(viewer string, after int) (factory.OrgMentionInbox, error) {
	out := factory.OrgMentionInbox{Notifications: []factory.OrgMentionNotification{}}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	// The page cursor counts only this recipient's rows. The shared sequence
	// is useful for ordering, but could reveal activity in other inboxes.
	rows, err := db.Query(`SELECT message_id, sender FROM org_message_mentions
		WHERE recipient = ? ORDER BY seq LIMIT ? OFFSET ?`, viewer, orgMessagePage, after)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var n factory.OrgMentionNotification
		if err := rows.Scan(&n.MessageID, &n.Sender); err != nil {
			return out, err
		}
		if rest, ok := strings.CutPrefix(n.MessageID, factory.ChatMentionPrefix); ok {
			n.Chat, _, _ = strings.Cut(rest, ":")
		}
		n.Cursor = after + len(out.Notifications) + 1
		out.Notifications = append(out.Notifications, n)
		out.NextCursor = n.Cursor
	}
	return out, rows.Err()
}

var (
	ErrOrgMessageGone   = errors.New("message not found")
	ErrOrgMessageSender = errors.New("only the sender can dismiss a link preview")
)

func (st *Store) DismissOrgUnfurl(viewer, peer, id string, expected int) (factory.OrgDirectMessage, error) {
	var msg factory.OrgDirectMessage
	a, b := directPair(viewer, peer)
	err := st.wsTx(func(tx *sql.Tx) error {
		var doc []byte
		err := tx.QueryRow(`SELECT doc FROM org_direct_messages WHERE id = ? AND first = ? AND second = ?`, id, a, b).Scan(&doc)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrOrgMessageGone
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(doc, &msg); err != nil {
			return err
		}
		if msg.Sender != viewer {
			return ErrOrgMessageSender
		}
		if msg.Revision != expected {
			return ErrPartStale
		}
		if msg.UnfurlDismissed {
			return nil
		}
		msg.UnfurlDismissed = true
		msg.Revision++
		doc, err = json.Marshal(msg)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE org_direct_messages SET doc = ? WHERE id = ?`, doc, id)
		return err
	})
	return msg, err
}

// AddOrgMentions notifies each recipient of messageID once: a recipient who
// already has it is left as they are. It answers the ones newly told.
func (st *Store) AddOrgMentions(sender, messageID string, recipients []string) ([]string, error) {
	var told []string
	err := st.wsTx(func(tx *sql.Tx) error {
		told = nil
		for _, recipient := range recipients {
			res, err := tx.Exec(`INSERT OR IGNORE INTO org_message_mentions (recipient, message_id, sender) VALUES (?, ?, ?)`, recipient, messageID, sender)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				told = append(told, recipient)
			}
		}
		return nil
	})
	return told, err
}

// DeliverOrgDirectMessages appends each message to its pair's thread at the
// thread's next revision, with its mentions, in one write. A message whose ID
// is already kept is not appended again: fresh says, message by message,
// which ones this call delivered, so a sender that names each message for
// what it carries (one run, one recipient) delivers it once however often it
// is sent.
func (st *Store) DeliverOrgDirectMessages(msgs []factory.OrgDirectMessage) (fresh []bool, err error) {
	fresh = make([]bool, len(msgs))
	err = st.wsTx(func(tx *sql.Tx) error {
		for i := range msgs {
			msg := &msgs[i]
			var kept int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM org_direct_messages WHERE id = ?`, msg.ID).Scan(&kept); err != nil {
				return err
			}
			if kept > 0 {
				continue
			}
			a, b := directPair(msg.Sender, msg.Recipient)
			current, err := directRevision(tx, a, b)
			if err != nil {
				return err
			}
			doc, err := json.Marshal(msg)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO org_direct_messages (id, first, second, position, doc) VALUES (?, ?, ?, ?, ?)`, msg.ID, a, b, current+1, doc); err != nil {
				return err
			}
			for _, recipient := range msg.Mentions {
				if _, err := tx.Exec(`INSERT INTO org_message_mentions (recipient, message_id, sender) VALUES (?, ?, ?)`, recipient, msg.ID, msg.Sender); err != nil {
					return err
				}
			}
			fresh[i] = true
		}
		return nil
	})
	return fresh, err
}
