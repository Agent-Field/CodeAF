package store

import (
	"context"
	"fmt"
)

// homeColumns are the columns the home chat area adds to the core schema:
//
//   - home_items.grp: the rundown group of a thread row (needs_you, moving,
//     fyi), so the desk can draw the group heads.
//   - home_chats.seen_seq / seen_at: the last item and time "What's new?"
//     covered; the next rundown counts threads changed after seen_at.
var homeColumns = []struct{ table, column, ddl string }{
	{"home_items", "grp", `ALTER TABLE home_items ADD COLUMN grp TEXT NOT NULL DEFAULT ''`},
	{"home_chats", "seen_seq", `ALTER TABLE home_chats ADD COLUMN seen_seq INTEGER NOT NULL DEFAULT 0`},
	{"home_chats", "seen_at", `ALTER TABLE home_chats ADD COLUMN seen_at INTEGER NOT NULL DEFAULT 0`},
}

// ensureHome adds the home area's columns once per store file. It is cheap
// to call on every method: each check is one pragma read.
func (s *Store) ensureHome(ctx context.Context) error {
	for _, c := range homeColumns {
		has, err := s.hasColumn(ctx, c.table, c.column)
		if err != nil {
			return err
		}
		if has {
			continue
		}
		if _, err := s.db.ExecContext(ctx, c.ddl); err != nil {
			if has, herr := s.hasColumn(ctx, c.table, c.column); herr == nil && has {
				continue
			}
			return fmt.Errorf("afibrain: add %s.%s: %w", c.table, c.column, err)
		}
	}
	return nil
}
