package store

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestTaskTimingHistoryKeepsTheSameLatest32WithTiesAndSelfExclusion(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	task := factory.WorkstreamTask{WS: "ws_history", Owner: factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "SANTOSH"}}
	empty := st.TaskTimingHistory()
	for _, read := range []func(factory.WorkstreamTask) ([]time.Duration, error){st.TaskRunTimings, st.TaskAskTimings, empty.Run, empty.Ask} {
		if got, err := read(task); got != nil || err != nil {
			t.Fatalf("without a database: %v, %v", got, err)
		}
	}
	db, err := st.wsDB(true)
	if err != nil {
		t.Fatal(err)
	}
	history := st.TaskTimingHistory()
	for _, tt := range []struct {
		table, date   string
		single, batch func(factory.WorkstreamTask) ([]time.Duration, error)
	}{
		{"task_run_timings", "done_at", st.TaskRunTimings, history.Run},
		{"task_ask_timings", "asked_at", st.TaskAskTimings, history.Ask},
	} {
		t.Run(tt.table, func(t *testing.T) {
			task := task
			insert := fmt.Sprintf("INSERT INTO %s (ws, task, task_owner, order_id, %s, elapsed_ns) VALUES (?, ?, ?, ?, ?, ?)", tt.table, tt.date)
			for i := range 36 {
				// Pairs share a timestamp so the cut can land within a tie.
				if _, err := db.Exec(insert, task.WS, fmt.Sprint(i), "person:santosh", "", fmt.Sprintf("%02d", i/2), i+1); err != nil {
					t.Fatal(err)
				}
			}
			for _, id := range []string{"absent", "35", "4", "0"} {
				task.ID = id
				want, err := tt.single(task)
				if err != nil {
					t.Fatal(err)
				}
				got, err := tt.batch(task)
				if err != nil || len(want) != 32 || !slices.Equal(got, want) {
					t.Fatalf("task %q got %v, %v, want %v", id, got, err, want)
				}
			}

			task.CameFrom.OrderID = "malformed"
			for i := range 33 {
				var elapsed any = i + 1
				if i == 0 {
					elapsed = "bad duration"
				}
				if _, err := db.Exec(insert, task.WS, fmt.Sprintf("bad-%d", i), "person:santosh", task.CameFrom.OrderID, fmt.Sprintf("%02d", i), elapsed); err != nil {
					t.Fatal(err)
				}
			}
			task.ID = "absent"
			want, err := tt.single(task)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := tt.batch(task); err != nil || len(got) != 32 || !slices.Equal(got, want) {
				t.Fatalf("an extra malformed row changed the result: %v, %v", got, err)
			}
			task.ID = "bad-32"
			_, wantErr := tt.single(task)
			_, gotErr := tt.batch(task)
			if gotErr == nil || wantErr == nil || gotErr.Error() != wantErr.Error() {
				t.Fatalf("selected malformed row = %v, want %v", gotErr, wantErr)
			}
		})
	}
}
