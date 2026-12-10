package store

import (
	"context"
	"database/sql"
	"testing"
)

func TestWorkstreamWALReadersDoNotQueueBehindTwoConnections(t *testing.T) {
	st := open(t)
	db, err := st.wsDB(true)
	if err != nil {
		t.Fatal(err)
	}
	if n := db.Stats().MaxOpenConnections; n < 16 || n > 64 {
		t.Fatalf("read pool=%d, want 16..64", n)
	}
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal=%q, %v; want wal", mode, err)
	}
	var held []*sql.Conn
	for range 2 {
		conn, err := db.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, conn)
	}
	defer func() {
		for _, conn := range held {
			conn.Close()
		}
	}()
	if grants, err := st.GrantsOn("workstream", "ws_missing"); err != nil || len(grants) != 0 {
		t.Fatalf("grants while connections held: %v, %v", grants, err)
	}
}
