package store

import (
	"context"
	"fmt"
)

// memoryColumns are the columns the memory area adds to the core schema:
//
//   - facts.confirmed_at: when an inferred fact was last reconfirmed (decay
//     counts weeks from it; 0 reads as recorded_at).
//   - policies.seen_at: JSON list of the last times a policy was recorded, so
//     reflection can tell "3 times in 4 weeks" from a lifetime count.
var memoryColumns = []struct{ table, column, ddl string }{
	{"facts", "confirmed_at", `ALTER TABLE facts ADD COLUMN confirmed_at INTEGER NOT NULL DEFAULT 0`},
	{"policies", "seen_at", `ALTER TABLE policies ADD COLUMN seen_at TEXT NOT NULL DEFAULT '[]'`},
}

// ensureMemory adds the memory area's columns once. It is cheap to call on
// every method: each check is one pragma read.
func (s *Store) ensureMemory(ctx context.Context) error {
	for _, c := range memoryColumns {
		has, err := s.hasColumn(ctx, c.table, c.column)
		if err != nil {
			return err
		}
		if has {
			continue
		}
		if _, err := s.db.ExecContext(ctx, c.ddl); err != nil {
			// Another caller may have added it in between.
			if has, herr := s.hasColumn(ctx, c.table, c.column); herr == nil && has {
				continue
			}
			return fmt.Errorf("afibrain: add %s.%s: %w", c.table, c.column, err)
		}
	}
	return nil
}

func (s *Store) hasColumn(ctx context.Context, table, column string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&n)
	return n > 0, err
}
