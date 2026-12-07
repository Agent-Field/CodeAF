package store

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const taskTimingSamples = 32

type taskTimingCohort struct{ ws, owner, order string }

type taskTimingRows struct {
	tasks    []string
	duration []time.Duration
	err      error
}

// TaskTimingHistory holds run and ask cohorts for one request.
type TaskTimingHistory struct {
	store      *Store
	runs, asks map[taskTimingCohort]taskTimingRows
}

// TaskTimingHistory starts an empty history so a request only reads the cohorts
// it needs and never reuses samples from an earlier request.
func (st *Store) TaskTimingHistory() *TaskTimingHistory {
	return &TaskTimingHistory{store: st}
}

func (h *TaskTimingHistory) samples(t factory.WorkstreamTask, cache *map[taskTimingCohort]taskTimingRows,
	op, query string, single func(factory.WorkstreamTask) ([]time.Duration, error)) ([]time.Duration, error) {
	key := taskTimingCohort{t.WS, taskTimingOwner(t), t.CameFrom.OrderID}
	rows, ok := (*cache)[key]
	if !ok {
		// The extra row replaces the sample lost when a task excludes itself.
		note(op)
		rows.duration, rows.err = h.store.readTaskTimings(query, &rows.tasks, key.ws, key.owner, key.order, taskTimingSamples+1)
		if *cache == nil {
			*cache = make(map[taskTimingCohort]taskTimingRows)
		}
		(*cache)[key] = rows
	}
	if rows.err != nil {
		// A malformed extra row or a task's own row could be outside the
		// original query. Let that query decide which tasks see the error.
		return single(t)
	}
	var out []time.Duration
	for i, elapsed := range rows.duration {
		if rows.tasks[i] == t.ID {
			continue
		}
		out = append(out, elapsed)
		if len(out) == taskTimingSamples {
			break
		}
	}
	return out, nil
}

func (st *Store) readTaskTimings(query string, ids *[]string, args ...any) ([]time.Duration, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return nil, err
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var samples []time.Duration
	for rows.Next() {
		var elapsed time.Duration
		if ids == nil {
			if err := rows.Scan(&elapsed); err != nil {
				return nil, err
			}
		} else {
			var id string
			if err := rows.Scan(&elapsed, &id); err != nil {
				return nil, err
			}
			*ids = append(*ids, id)
		}
		samples = append(samples, elapsed)
	}
	return samples, rows.Err()
}
