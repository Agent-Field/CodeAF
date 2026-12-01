package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// Follow tables made before followed_at existed gain the column once, keeping
// their rows with an empty start, and a second open changes nothing.
func TestFollowTablesGainFollowedAt(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE task_follows (ws TEXT NOT NULL, task TEXT NOT NULL, person TEXT NOT NULL, seq INTEGER NOT NULL, rev INTEGER, PRIMARY KEY (ws, task, person));
		CREATE TABLE object_follows (ws TEXT NOT NULL, person TEXT NOT NULL, kind TEXT NOT NULL, object TEXT NOT NULL, rev INTEGER NOT NULL, position INTEGER NOT NULL, seen_rev INTEGER NOT NULL, PRIMARY KEY(ws,person,kind,object));
		INSERT INTO task_follows VALUES ('ws','t1','abir',0,1);
		INSERT INTO object_follows VALUES ('ws','abir','project','ws',1,1,1);`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := addFollowStart(db); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"task_follows", "object_follows"} {
		var at string
		if err := db.QueryRow(`SELECT followed_at FROM ` + table).Scan(&at); err != nil || at != "" {
			t.Fatalf("%s followed_at = %q, %v", table, at, err)
		}
	}
}
