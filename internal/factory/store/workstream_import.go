package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ErrImportChecked ends a dry import (ImportWorkstreamContents): everything
// was admitted, and nothing is kept.
var ErrImportChecked = errors.New("import checked")

// ImportWorkstreamContents completes a retryable import without replacing
// anything already imported. Files and tasks commit together, with stable ids.
//
// AN IMPORT IS A MOVE (review round 8 of PR 3170): a task brought along came
// in by its id with none of the move door's rules, so a copy of a task
// another project here held, or a release's receipt, arrived done, with a
// review its mover answered. Now admit, the move door's admission, is told
// each task with its own thread lines and this server's record of it
// (movedRecord, not counting this project's own row, so a retry is judged as
// the first import was), in the same write; it may change both, which are
// then what is kept, and a refusal keeps nothing. dry checks the whole import
// and keeps nothing, answering ErrImportChecked when all of it would arrive.
func (st *Store) ImportWorkstreamContents(ws string, files []factory.WorkstreamFile, tasks []factory.WorkstreamTask, events []factory.WorkstreamTaskEvent,
	admit func(record *TaskRecord, t *factory.WorkstreamTask, thread *[]factory.WorkstreamTaskEvent) error, dry bool) error {
	if _, err := st.filesDB(true); err != nil {
		return err
	}
	return st.wsTx(func(tx *sql.Tx) error {
		for _, f := range files {
			f.WS = ws
			f.Rev = 1
			doc, err := json.Marshal(f)
			if err != nil {
				return err
			}
			var existing string
			checkErr := tx.QueryRow(`SELECT doc FROM workstream_files WHERE ws=? AND id=?`, ws, f.ID).Scan(&existing)
			if checkErr == nil && existing != string(doc) {
				return fmt.Errorf("file %s already exists with different contents; its source was kept", f.ID)
			}
			if checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows) {
				return checkErr
			}
			if _, err = tx.Exec(`INSERT OR IGNORE INTO workstream_files(ws,id,rev,doc) VALUES (?,?,?,?)`, ws, f.ID, f.Rev, string(doc)); err != nil {
				return err
			}
		}
		tw := TaskWrite{tx: tx}
		imported := map[string]bool{}
		for _, t := range tasks {
			imported[t.ID] = true
		}
		var lines []factory.WorkstreamTaskEvent
		for _, e := range events {
			if !imported[e.Task] {
				lines = append(lines, e)
			}
		}
		for _, t := range tasks {
			t.WS, t.Rev = ws, 1
			t.ForYou, t.Run = nil, nil
			var thread []factory.WorkstreamTaskEvent
			for _, e := range events {
				if e.Task == t.ID {
					thread = append(thread, e)
				}
			}
			var existing string
			err := tx.QueryRow(`SELECT doc FROM tasks WHERE ws=? AND id=?`, ws, t.ID).Scan(&existing)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			again := err == nil
			if admit != nil {
				record, err := movedRecord(tw, t.ID, ws, false)
				if err != nil {
					return err
				}
				if err := admit(record, &t, &thread); err != nil {
					return err
				}
				if record != nil && record.Held {
					return factory.TaskRefused(factory.ErrMovedStillHere)
				}
			}
			lines = append(lines, thread...)
			if again {
				var kept factory.WorkstreamTask
				if err := json.Unmarshal([]byte(existing), &kept); err != nil {
					return err
				}
				askedAtOf(&t, kept)
				doc, err := json.Marshal(t)
				if err != nil {
					return err
				}
				if existing != string(doc) {
					return fmt.Errorf("task %s already exists with different work; its source was kept", t.ID)
				}
				continue
			}
			if err = tw.Put(t, 0); err != nil {
				return err
			}
		}
		for _, e := range lines {
			doc, err := json.Marshal(e)
			if err != nil {
				return err
			}
			var previousWS, previousDoc string
			checkErr := tx.QueryRow(`SELECT ws,doc FROM task_events WHERE id=?`, e.ID).Scan(&previousWS, &previousDoc)
			if checkErr == nil && (previousWS != ws || previousDoc != string(doc)) {
				return fmt.Errorf("this task thread already belongs to another import; its source was kept")
			}
			if checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows) {
				return checkErr
			}
			if _, err = tx.Exec(`INSERT OR IGNORE INTO task_events(ws,task,id,doc) VALUES (?,?,?,?)`, ws, e.Task, e.ID, string(doc)); err != nil {
				return err
			}
		}
		if dry {
			return ErrImportChecked
		}
		return nil
	})
}

// askedAtOf gives t's questions the times kept's were asked: a retried
// import stamps them anew (factory.StampMovedAsks), and is the same import.
func askedAtOf(t *factory.WorkstreamTask, kept factory.WorkstreamTask) {
	at := map[string]string{}
	for _, a := range kept.Asks {
		at[a.ID] = a.AskedAt
	}
	if kept.Ask != nil {
		at[kept.Ask.ID] = kept.Ask.AskedAt
	}
	if t.Ask != nil {
		ask := *t.Ask
		ask.AskedAt = at[ask.ID]
		t.Ask = &ask
	}
	t.Asks = slices.Clone(t.Asks)
	for i := range t.Asks {
		t.Asks[i].AskedAt = at[t.Asks[i].ID]
	}
}
