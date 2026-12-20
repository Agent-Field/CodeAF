package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A ROW HAS TWO IDS. id is what the notice is ("canvas/<canvas>/<mark>",
// "share/chat/<chat>/<grant>"): it keeps one notice per event, and a window
// reads what kind of notice it is from it. pub is the row's own id, random
// and meaningless ([factory.ActivityNotice] Pub): a notice whose source its
// reader may no longer open is blanked on the way out and sent under pub, so
// its id does not say what the source was. A cursor and a read mark name a
// row by either.
const activityFeedSchema = `
CREATE TABLE IF NOT EXISTS activity_feed (
	person TEXT NOT NULL,
	id TEXT NOT NULL,
	at INTEGER NOT NULL,
	body BLOB NOT NULL,
	seen INTEGER NOT NULL DEFAULT 0,
	pub TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (person, id)
);
CREATE INDEX IF NOT EXISTS activity_feed_order ON activity_feed (person, at DESC, id DESC);
CREATE INDEX IF NOT EXISTS activity_feed_age ON activity_feed (at);`

// activityPubID is the SQL that makes a row's own id.
const activityPubID = `'n_' || lower(hex(randomblob(12)))`

// addActivityPublicID gives every notice its own id: a history kept before
// rows had one keeps every row and read mark, and each row is given an id.
func addActivityPublicID(db *sql.DB) error {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('activity_feed') WHERE name='pub'`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := db.Exec(`ALTER TABLE activity_feed ADD COLUMN pub TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if _, err := db.Exec(`UPDATE activity_feed SET pub = ` + activityPubID + ` WHERE pub = ''`); err != nil {
		return err
	}
	_, err := db.Exec(`CREATE INDEX IF NOT EXISTS activity_feed_pub ON activity_feed (person, pub)`)
	return err
}

const ActivityPageSize = 200

// ActivityKeepFor is how long a notice stays in a person's history. The
// history is news, not the record: the task, the Ask or the comment a notice
// points at is kept where it lives, and what still needs someone is read from
// there. Past this age a notice is forgotten, read or not, for everyone
// ([Store.PruneActivity]), so the table holds a season and not every year.
const ActivityKeepFor = 90 * 24 * time.Hour

// PruneActivity forgets every notice dated before the given moment, whoever
// it was for, and answers how many it forgot. The caller names the moment
// because the clock is the caller's. Nothing to forget costs one indexed read
// and no write.
func (st *Store) PruneActivity(before time.Time) (int64, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return 0, err
	}
	var one int
	err = db.QueryRow(`SELECT 1 FROM activity_feed WHERE at < ? LIMIT 1`, before.UnixMilli()).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var forgotten int64
	err = st.wsTx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM activity_feed WHERE at < ?`, before.UnixMilli())
		if err != nil {
			return err
		}
		forgotten, err = res.RowsAffected()
		return err
	})
	return forgotten, err
}

// ActivityKept is the id of every notice person's history holds, so a reader
// that worked out what is news writes only what is not kept yet.
func (st *Store) ActivityKept(person string) (map[string]bool, error) {
	kept := map[string]bool{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return kept, err
	}
	rows, err := db.Query(`SELECT id FROM activity_feed WHERE person = ?`, person)
	if err != nil {
		return kept, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return kept, err
		}
		kept[id] = true
	}
	return kept, rows.Err()
}

func (st *Store) ActivityUpdate(person string, update factory.ActivityUpdate) error {
	return st.wsTx(func(tx *sql.Tx) error {
		for _, notice := range update.Notices {
			if err := keepActivity(tx, person, notice); err != nil {
				return err
			}
		}
		if update.Read == "" {
			return nil
		}
		// A row is named by its own id when it was sent blanked, else by the notice's.
		_, err := tx.Exec(`UPDATE activity_feed SET seen = 1 WHERE person = ? AND (pub = ? OR id = ?)`, person, update.Read, update.Read)
		return err
	})
}

func (st *Store) ActivityFeed(person string, before int64, beforeID string) (factory.ActivityFeed, error) {
	feed := factory.ActivityFeed{Notices: []factory.ActivityNotice{}}
	db, err := st.wsDB(true)
	if err != nil {
		return feed, err
	}
	query := `SELECT body, seen, pub FROM activity_feed WHERE person = ?`
	args := []any{person}
	if beforeID != "" {
		// beforeID is the last row's id as it was sent: its own id when it
		// was blanked, else the notice's. The order is by the notice's.
		query += ` AND (at, id) < (?, COALESCE((SELECT id FROM activity_feed WHERE person = ? AND pub = ?), ?))`
		args = append(args, before, person, beforeID, beforeID)
	}
	rows, err := db.Query(query+` ORDER BY at DESC, id DESC LIMIT ?`, append(args, ActivityPageSize+1)...)
	if err != nil {
		return feed, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(feed.Notices) == ActivityPageSize {
			feed.More = true
			break
		}
		var body []byte
		var read bool
		var pub string
		if err := rows.Scan(&body, &read, &pub); err != nil {
			return feed, err
		}
		var notice factory.ActivityNotice
		if err := json.Unmarshal(body, &notice); err != nil {
			return feed, err
		}
		notice.Pub, notice.Read = pub, read
		feed.Notices = append(feed.Notices, notice)
	}
	return feed, rows.Err()
}

func keepActivity(tx *sql.Tx, person string, notice factory.ActivityNotice) error {
	notice.Read = false
	notice.Title = clipActivity(notice.Title, 1024)
	notice.Source = clipActivity(notice.Source, 1024)
	notice.Preview = clipActivity(notice.Preview, 8192)
	body, err := json.Marshal(notice)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT OR IGNORE INTO activity_feed (person, id, at, body, pub) VALUES (?, ?, ?, ?, `+activityPubID+`)`, person, notice.ID, notice.At, body)
	return err
}

type taskNoticeWriter struct {
	tx        *sql.Tx
	task      factory.WorkstreamTask
	workspace string
}

func (w taskNoticeWriter) notice(person, id, title, who, preview, at, sub string) error {
	when, err := time.Parse(time.RFC3339Nano, at)
	if err != nil || person == "" {
		return nil
	}
	source := w.workspace
	if who != "" {
		source = who + " · " + source
	}
	return keepActivity(w.tx, person, factory.ActivityNotice{
		ID: "task/" + w.task.ID + "/" + id, At: when.UnixMilli(), Title: title, Source: source, Preview: preview,
		Target: factory.ActivityTarget{Kind: "task", WS: w.task.WS, Object: w.task.ID, Sub: sub},
	})
}

func (w TaskWrite) taskNoticeWriter(t factory.WorkstreamTask) (taskNoticeWriter, error) {
	var doc []byte
	err := w.tx.QueryRow(`SELECT doc FROM workstreams WHERE id = ?`, t.WS).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return taskNoticeWriter{tx: w.tx, task: t}, nil
	}
	var ws factory.OrgWorkstream
	if err == nil {
		err = json.Unmarshal(doc, &ws)
	}
	return taskNoticeWriter{tx: w.tx, task: t, workspace: ws.Name}, err
}

func (w TaskWrite) keepTaskNotices(t factory.WorkstreamTask) error {
	n, err := w.taskNoticeWriter(t)
	if err != nil {
		return err
	}
	if key, by, at, ok := factory.TaskAssignedNotice(t); ok {
		if err := n.notice(t.Owner.ID, key, "Task assigned to you", by.Name, t.Title, at, ""); err != nil {
			return err
		}
	}
	asks := append([]factory.TaskAsk(nil), t.Asks...)
	if t.Ask != nil {
		asks = append(asks, *t.Ask)
	}
	for _, ask := range asks {
		person, who := t.Owner.ID, t.DoneBy.Name
		if ask.Decider != nil {
			person = ask.Decider.ID
		}
		if ask.By != nil {
			who = ask.By.Name
		}
		if err := n.notice(person, "ask/"+ask.ID, ask.Title, who, ask.Detail, ask.AskedAt, ask.ID); err != nil {
			return err
		}
	}
	if t.DoneBy.Kind != factory.TaskByPerson && t.State == factory.TaskFailed {
		for _, person := range []string{t.Owner.ID, t.CreatedBy.ID} {
			if err := n.notice(person, "run-failed/"+t.UpdatedAt, "Run failed: "+t.Title, t.DoneBy.Name, t.StateReason, t.UpdatedAt, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w TaskWrite) keepTaskEventNotice(ws string, e factory.WorkstreamTaskEvent) error {
	// A change of who does it is written "from Ann Avery to Afi" (a change of
	// owner is "Handed to …", and its new owner is told by Task assigned to you).
	doerChanged := e.Kind == factory.TaskEventHanded && strings.HasPrefix(e.Text, "from ")
	if e.Kind != factory.TaskEventComment && e.Kind != factory.TaskEventPosted && e.Kind != factory.TaskEventMade && !doerChanged {
		return nil
	}
	var doc []byte
	err := w.tx.QueryRow(`SELECT doc FROM tasks WHERE ws = ? AND id = ?`, ws, e.Task).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var t factory.WorkstreamTask
	if err := json.Unmarshal(doc, &t); err != nil {
		return err
	}
	n, err := w.taskNoticeWriter(t)
	if err != nil {
		return err
	}
	people := map[string]string{}
	preview := e.Text
	switch {
	case doerChanged:
		// SOMEONE ELSE CHANGED WHO DOES YOUR TASK (usability walkthrough
		// 2026-12-19, #54): its owner is told, and the line names who did it.
		if t.Owner.Kind != factory.TaskOwnerPerson || factory.NormalizeHandle(t.Owner.ID) == factory.NormalizeHandle(e.By.ID) {
			return nil
		}
		people[t.Owner.ID] = "Who does it changed on " + t.Title
		who := e.By.Name
		if who == "" {
			who = e.By.ID
		}
		preview = who + " handed this " + e.Text
	case e.Kind == factory.TaskEventMade:
		for _, id := range []string{t.Owner.ID, t.CreatedBy.ID} {
			people[id] = "Result ready"
		}
	default:
		people[t.Owner.ID] = "New comment on " + t.Title
		for _, person := range e.Mentions {
			people[person] = "You were mentioned in " + t.Title
		}
		delete(people, e.By.ID)
	}
	for person, title := range people {
		if err := n.notice(person, "event/"+e.ID, title, e.By.Name, preview, e.At, e.ID); err != nil {
			return err
		}
	}
	return nil
}

func clipActivity(s string, max int) string {
	for len(s) > max {
		_, span := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-span]
	}
	return s
}

func (st *Store) KeepActivityFor(people []string, notice factory.ActivityNotice) error {
	return st.wsTx(func(tx *sql.Tx) error {
		for _, person := range people {
			if err := keepActivity(tx, person, notice); err != nil {
				return err
			}
		}
		return nil
	})
}
