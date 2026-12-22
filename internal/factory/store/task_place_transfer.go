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
// none; it may change req.Payload's task and thread, which are then what is
// kept. A refusal from it keeps nothing, so nothing holds the task's id.
//
// ON ONE SERVER, ONLY A RELEASED TASK ARRIVES (review round 6 of PR 3170): a
// prepare and an accept needed no release, so whoever looked after a project
// copied a task still in review there, done, into a project of their own.
// Neither is kept while another of this server's projects holds the task,
// even hidden (the record's Held, which admit is told first, so it may answer
// a mover who cannot see that project as it would for no task at all).
//
// A TOKEN NAMES ONE TRANSFER (review round 7 of PR 3170): a token kept for
// another project, task, revision or person answered 500, its second row
// refused by the table. Now it is read by the token alone, and any other use
// of it is stale.
func (st *Store) TransferTask(ws, id, person string, req TaskPlaceTransfer, authorize func(factory.OrgWorkstream, *factory.WorkstreamTask) error, admit func(record *TaskRecord) error) (*TaskTransferPayload, error) {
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

		var phase, raw, keptWS, keptTask, keptPerson string
		var keptRev int
		err = tw.tx.QueryRow(`SELECT phase,payload,ws,task,rev,person FROM task_place_transfers WHERE token=?`, req.Token).Scan(&phase, &raw, &keptWS, &keptTask, &keptRev, &keptPerson)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		case keptWS != ws || keptTask != id || keptRev != req.Rev || keptPerson != person:
			return ErrTaskStale
		}
		switch req.Action {
		case "prepare", "accept":
			if phase == "accepted" || (phase == "prepared" && req.Action == "prepare") {
				return nil
			}
			record, err := movedRecord(tw, id, ws, true)
			if err != nil {
				return err
			}
			if admit != nil {
				if err := admit(record); err != nil {
					return err
				}
			}
			if record != nil && record.Held {
				return factory.TaskRefused(factory.ErrMovedStillHere)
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
			_, err = tw.tx.Exec(`UPDATE task_place_transfers SET phase='accepted' WHERE token=?`, req.Token)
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

// TaskRecord is this server's own record of a task arriving in one of its
// projects (movedRecord): the task and its thread as one of its projects
// keeps it now (Kept; Held when that is not the project it arrives in), else
// as its latest release left it, with who released it (ReleasedBy).
type TaskRecord struct {
	TaskTransferPayload
	Kept, Held bool
	ReleasedBy string
}

// movedRecord is this server's own record of task id arriving in ws, found by
// the id alone: the task as one of its projects keeps it now, hidden or not
// (another project's first), else as its latest release left it, with its
// thread. nil when there is neither: the task comes from another server. The
// revision a move names is the client's, so it never picks the record (review
// round 6 of PR 3170). here is whether ws's own row counts: an import's retry
// is judged by the record it first arrived with.
func movedRecord(tw TaskWrite, id, ws string, here bool) (*TaskRecord, error) {
	var kept int
	var at, doc, by string
	err := tw.tx.QueryRow(`SELECT ws, rev, doc FROM tasks WHERE id=? AND (? OR ws<>?) ORDER BY ws=? ASC, rowid DESC LIMIT 1`, id, here, ws, ws).Scan(&at, &kept, &doc)
	switch {
	case err == nil:
		task, err := decodeWorkstreamTask(kept, doc)
		if err != nil {
			return nil, err
		}
		task.WS = at
		events, err := tw.Events(at, id)
		return &TaskRecord{TaskTransferPayload: TaskTransferPayload{Task: task, Events: events}, Kept: true, Held: at != ws}, err
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	err = tw.tx.QueryRow(`SELECT payload, person FROM task_place_transfers WHERE task=? AND phase='released'
		ORDER BY rowid DESC LIMIT 1`, id).Scan(&doc, &by)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	released := TaskRecord{ReleasedBy: by}
	if err := json.Unmarshal([]byte(doc), &released.TaskTransferPayload); err != nil {
		return nil, err
	}
	return &released, nil
}
