package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const activityFeedSchema = `
CREATE TABLE IF NOT EXISTS activity_feed (
	person TEXT NOT NULL,
	id TEXT NOT NULL,
	at INTEGER NOT NULL,
	body BLOB NOT NULL,
	seen INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (person, id)
);
CREATE INDEX IF NOT EXISTS activity_feed_order ON activity_feed (person, at DESC, id DESC);
CREATE INDEX IF NOT EXISTS activity_feed_age ON activity_feed (at);`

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
		_, err := tx.Exec(`UPDATE activity_feed SET seen = 1 WHERE person = ? AND id = ?`, person, update.Read)
		return err
	})
}

func (st *Store) ActivityFeed(person string, before int64, beforeID string) (factory.ActivityFeed, error) {
	feed := factory.ActivityFeed{Notices: []factory.ActivityNotice{}}
	db, err := st.wsDB(true)
	if err != nil {
		return feed, err
	}
	query := `SELECT body, seen FROM activity_feed WHERE person = ?`
	args := []any{person}
	if beforeID != "" {
		query += ` AND (at, id) < (?, ?)`
		args = append(args, before, beforeID)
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
		if err := rows.Scan(&body, &read); err != nil {
			return feed, err
		}
		var notice factory.ActivityNotice
		if err := json.Unmarshal(body, &notice); err != nil {
			return feed, err
		}
		notice.Read = read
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
	_, err = tx.Exec(`INSERT OR IGNORE INTO activity_feed (person, id, at, body) VALUES (?, ?, ?, ?)`, person, notice.ID, notice.At, body)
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
	if t.Owner.Kind == factory.TaskOwnerPerson && t.HandedBy != nil && t.HandedBy.ID != t.Owner.ID {
		if err := n.notice(t.Owner.ID, "assigned/"+t.HandedBy.ID+"/"+t.Owner.ID, "Task assigned to you", t.HandedBy.Name, t.Title, t.UpdatedAt, ""); err != nil {
			return err
		}
	} else if t.Owner.Kind == factory.TaskOwnerPerson && t.CreatedBy.ID != t.Owner.ID && t.CreatedBy.ID != "" {
		if err := n.notice(t.Owner.ID, "assigned/"+t.CreatedBy.ID+"/"+t.Owner.ID, "Task assigned to you", t.CreatedBy.Name, t.Title, t.CreatedAt, ""); err != nil {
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
	if e.Kind != factory.TaskEventComment && e.Kind != factory.TaskEventPosted && e.Kind != factory.TaskEventMade {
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
	switch e.Kind {
	case factory.TaskEventMade:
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
		if err := n.notice(person, "event/"+e.ID, title, e.By.Name, e.Text, e.At, e.ID); err != nil {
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
