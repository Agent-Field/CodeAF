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
func (st *Store) TransferTask(ws, id, person string, req TaskPlaceTransfer, authorize func(factory.OrgWorkstream, *factory.WorkstreamTask) error) (*TaskTransferPayload, error) {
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
