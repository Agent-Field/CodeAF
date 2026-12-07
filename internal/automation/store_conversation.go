package automation

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

// RunConversationID identifies a saved brief conversation independently of its path.
func RunConversationID(run int64) string { return "order-run-" + strconv.FormatInt(run, 10) }

// ParseRunConversationID accepts only the canonical identifier for a positive run.
func ParseRunConversationID(id string) (int64, bool) {
	n, ok := strings.CutPrefix(id, "order-run-")
	if !ok {
		return 0, false
	}
	run, err := strconv.ParseInt(n, 10, 64)
	return run, err == nil && run > 0 && RunConversationID(run) == id
}

const runConversationSchema = `
CREATE TABLE IF NOT EXISTS run_conversations (run_id INTEGER PRIMARY KEY, conversation_id TEXT NOT NULL);
CREATE TRIGGER IF NOT EXISTS run_conversations_delete AFTER DELETE ON runs
BEGIN DELETE FROM run_conversations WHERE run_id = OLD.id; END;
`

func ensureRunConversations(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, runConversationSchema)
	return err
}
