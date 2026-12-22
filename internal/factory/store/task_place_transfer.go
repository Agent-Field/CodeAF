package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const taskPlaceTransferSchema = `
CREATE TABLE IF NOT EXISTS task_place_transfers (
	token TEXT PRIMARY KEY, ws TEXT NOT NULL, task TEXT NOT NULL, rev INTEGER NOT NULL,
	person TEXT NOT NULL, phase TEXT NOT NULL, payload TEXT NOT NULL
);`

type TaskTransferPayload struct {
	Task   factory.WorkstreamTask        `json:"task"`
	Events []factory.WorkstreamTaskEvent `json:"events"`
}

type TaskPlaceTransfer struct {
	Token   string               `json:"token"`
	Rev     int                  `json:"rev"`
	Person  string               `json:"person"`
	Action  string               `json:"action"`
	Payload *TaskTransferPayload `json:"payload,omitempty"`
}

// TransferTask serializes task starts and both ends of a transfer with task writes.
// A released task has no live row. Its immutable receipt is readable by the same
// caller on retry. An accepted receipt never creates the task a second time.
//
// admit is told, in the same write, before a prepare or an accept is kept,
// this server's own record of the task arriving (movedRecord), nil when it has
// none; it may change req.Payload's task, which is then what is kept.
func (st *Store) TransferTask(ws, id, person string, req TaskPlaceTransfer, authorize func(factory.OrgWorkstream, *factory.WorkstreamTask) error, admit func(record *factory.WorkstreamTask) error) (*TaskTransferPayload, error) {
	var out *TaskTransferPayload
	err := st.EditWorkstreamTasks(func(tw TaskWrite) error {
		project, found, err := readWorkstream(tw.tx, ws)
		if err != nil {
			return err
		}
		if !found {
			return ErrTaskGone
		}
		if err := authorize(project, nil); err != nil {
			return err
		}

		var phase, raw string
		err = tw.tx.QueryRow(`SELECT phase,payload FROM task_place_transfers WHERE token=? AND ws=? AND task=? AND rev=? AND person=?`, req.Token, ws, id, req.Rev, person).Scan(&phase, &raw)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		switch req.Action {
		case "prepare", "accept":
			if phase == "accepted" || (phase == "prepared" && req.Action == "prepare") {
				return nil
			}
			if admit != nil {
				record, err := movedRecord(tw.tx, ws, id, req.Rev)
				if err != nil {
					return err
				}
				if err := admit(record); err != nil {
					return err
				}
			}
			if (req.Action == "accept" && phase != "prepared") || (req.Action == "prepare" && phase != "") {
				return ErrTaskStale
			}
			var exists bool
			if err := tw.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM tasks WHERE ws=? AND id=?)`, ws, id).Scan(&exists); err != nil {
				return err
			}
			if exists {
				return ErrTaskStale
			}
			if req.Action == "prepare" {
				for _, event := range req.Payload.Events {
					if err := tw.tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM task_events WHERE id=?)`, event.ID).Scan(&exists); err != nil {
						return err
					}
					if exists {
						return ErrTaskStale
					}
				}
				_, err := tw.tx.Exec(`INSERT INTO task_place_transfers VALUES (?,?,?,?,?,'prepared','')`, req.Token, ws, id, req.Rev, person)
				return err
			}
			payload := req.Payload
			if err := tw.Put(payload.Task, 0); err != nil {
				return err
			}
			if err := tw.Append(ws, payload.Events...); err != nil {
				return err
			}
			_, err := tw.tx.Exec(`UPDATE task_place_transfers SET phase='accepted' WHERE token=?`, req.Token)
			return err
		case "inspect", "release":
			if phase == "released" {
				return json.Unmarshal([]byte(raw), &out)
			}
			if phase != "" {
				return ErrTaskStale
			}
			all, err := tw.Tasks(ws)
			if err != nil {
				return err
			}
			for _, task := range all {
				if task.ID != id {
					continue
				}
				if task.Rev != req.Rev {
					return ErrTaskStale
				}
				if err := authorize(project, &task); err != nil {
					return err
				}
				for _, other := range all {
					for _, wait := range other.WaitingOn {
						if wait == id {
							return factory.TaskRefused("Move this task after the tasks waiting on it are unlinked")
						}
					}
					if other.Parent == id {
						return factory.TaskRefused("This task's subtasks stay in its project")
					}
				}
				events, err := tw.Events(ws, id)
				if err != nil {
					return err
				}
				out = &TaskTransferPayload{Task: task, Events: events}
				if req.Action == "inspect" {
					return nil
				}
				doc, err := json.Marshal(out)
				if err != nil {
					return err
				}
				if _, err := tw.tx.Exec(`INSERT INTO task_place_transfers VALUES (?,?,?,?,?,'released',?)`, req.Token, ws, id, req.Rev, person, string(doc)); err != nil {
					return err
				}
				return tw.Delete(ws, id)
			}
			return ErrTaskGone
		default:
			return factory.TaskInvalid("unknown task transfer action")
		}
	})
	return out, err
}

// movedRecord is this server's own record of task id arriving in ws at rev:
// the task as another of its projects keeps it now, at that rev (before its
// release), else as its latest release at that rev left it. nil when there is
// neither: the task comes from another server.
func movedRecord(tx *sql.Tx, ws, id string, rev int) (*factory.WorkstreamTask, error) {
	var kept int
	var doc string
	err := tx.QueryRow(`SELECT rev, doc FROM tasks WHERE id=? AND ws<>? AND rev=?
		AND NOT EXISTS (SELECT 1 FROM task_deletions d WHERE d.ws=tasks.ws AND d.id=tasks.id)
		ORDER BY rowid DESC LIMIT 1`, id, ws, rev).Scan(&kept, &doc)
	switch {
	case err == nil:
		task, err := decodeWorkstreamTask(kept, doc)
		return &task, err
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	err = tx.QueryRow(`SELECT payload FROM task_place_transfers WHERE task=? AND rev=? AND phase='released'
		ORDER BY rowid DESC LIMIT 1`, id, rev).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var released TaskTransferPayload
	if err := json.Unmarshal([]byte(doc), &released); err != nil {
		return nil, err
	}
	return &released.Task, nil
}
