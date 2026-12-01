package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const chatMoveSchema = `CREATE TABLE IF NOT EXISTS chat_moves (
	token TEXT PRIMARY KEY, chat TEXT NOT NULL UNIQUE, doc TEXT NOT NULL
)`

// ChatMove keeps the exact output revisions the move can undo.
type ChatMove struct {
	Token, Chat, Actor, From, To string
	Tasks                        []factory.WorkstreamTask
	Files                        []factory.WorkstreamFile
}

func (m ResourceMove) ChatMove(token string) (ChatMove, error) {
	if _, err := m.db.Exec(chatMoveSchema); err != nil {
		return ChatMove{}, err
	}
	var data string
	err := m.db.QueryRow("SELECT doc FROM chat_moves WHERE token=?", token).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return ChatMove{}, nil
	}
	var plan ChatMove
	if err != nil {
		return plan, err
	}
	return plan, json.Unmarshal([]byte(data), &plan)
}

// SaveChatMove commits the resource and its transferable rows together. The
// folder operation runs last, so a failed rename cancels the database write.
// The caller holds WithResourceMove across any filesystem rollback.
func (m ResourceMove) SaveChatMove(next Resource, plan ChatMove, undo bool, at time.Time, rename func() error) error {
	if _, err := m.db.Exec(chatMoveSchema); err != nil {
		return err
	}
	return workstreamTx(m.db, func(tx *sql.Tx) error {
		if err := writeResource(tx, next, true, false); err != nil {
			return err
		}
		if err := moveChatTaskRows(tx, plan, undo, at); err != nil {
			return err
		}
		if err := moveChatFileRows(tx, plan, undo, at); err != nil {
			return err
		}
		if undo {
			if _, err := tx.Exec("DELETE FROM chat_moves WHERE token=?", plan.Token); err != nil {
				return err
			}
		} else {
			data, err := json.Marshal(plan)
			if err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO chat_moves(token,chat,doc) VALUES (?,?,?) ON CONFLICT(chat) DO UPDATE SET token=excluded.token,doc=excluded.doc", plan.Token, plan.Chat, string(data)); err != nil {
				return err
			}
		}
		return rename()
	})
}

func moveChatTaskRows(tx *sql.Tx, plan ChatMove, undo bool, at time.Time) error {
	if len(plan.Tasks) == 0 {
		return nil
	}
	from, to, bump := plan.From, plan.To, 1
	if undo {
		from, to, bump = to, from, 2
	}
	tw := TaskWrite{tx: tx}
	src, err := tw.Tasks(from)
	if err != nil {
		return err
	}
	byID := make(map[string]factory.WorkstreamTask, len(src))
	for _, task := range src {
		byID[task.ID] = task
	}
	for _, original := range plan.Tasks {
		cur, ok := byID[original.ID]
		if !ok || cur.Rev != original.Rev+bump-1 {
			return ErrTaskStale
		}
		var hasRun bool
		err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM task_runs WHERE ws=? AND task=?)
			OR EXISTS (SELECT 1 FROM resources WHERE kind=? AND id=?)`, from, cur.ID, SessionKind, TaskSessionID(from, cur.ID)).Scan(&hasRun)
		if err != nil {
			return err
		}
		if hasRun {
			return ErrTaskStale
		}
		if err := tw.Move(from, to, cur.ID); err != nil {
			return err
		}
		cur.WS, cur.Rev, cur.UpdatedAt = to, cur.Rev+1, at.Format(time.RFC3339Nano)
		if err := tw.Put(cur, 0); err != nil {
			return err
		}
	}
	return nil
}

func moveChatFileRows(tx *sql.Tx, plan ChatMove, undo bool, at time.Time) error {
	if len(plan.Files) == 0 {
		return nil
	}
	from, to, bump := plan.From, plan.To, 1
	if undo {
		from, to, bump = to, from, 2
	}
	src, err := readFiles(tx, from)
	if err != nil {
		return err
	}
	dst, err := readFiles(tx, to)
	if err != nil {
		return err
	}
	for _, original := range plan.Files {
		cur, ok := src[original.ID]
		if !ok || cur.Rev != original.Rev+bump-1 {
			return ErrFileGone
		}
		if _, taken := dst[cur.ID]; taken {
			return ErrFileIDTaken
		}
		folder := ""
		if undo && original.Folder != "" {
			parent, ok := dst[original.Folder]
			if !ok || parent.DeletedAt != nil || parent.Kind != factory.FileFolder {
				return ErrFileNoFolder
			}
			folder = original.Folder
		}
		cur.WS, cur.Rev, cur.Folder, cur.ChangedAt, cur.ChangedBy = to, cur.Rev+1, folder, at, plan.Actor
		data, err := json.Marshal(cur)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE workstream_files SET ws=?,rev=?,doc=? WHERE ws=? AND id=?", to, cur.Rev, string(data), from, cur.ID); err != nil {
			return err
		}
	}
	return nil
}
