package store

import (
	"encoding/json"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A STOPPED PLAN'S HOLD (E2) ─────────────────────────────────────────────
//
// Stop the plan stops the task that is running and holds the rest: they stay
// up next and nothing of the plan starts by itself until a person starts the
// plan again. The hold is the plan's, never a task's, so a task's own word on
// starting (its Starts) is kept as it was and applies again once the hold is
// lifted. One row per held plan, with the tasks the stop stopped, which the
// plan's Start starts again; Start all on the plan lifts it.

const taskPlanHoldsSchema = `
CREATE TABLE IF NOT EXISTS task_plan_holds (
	ws      TEXT NOT NULL,
	grp     TEXT NOT NULL,
	by_id   TEXT NOT NULL,
	by_name TEXT NOT NULL,
	at      TEXT NOT NULL,
	stopped TEXT NOT NULL DEFAULT '[]',
	PRIMARY KEY (ws, grp)
);
`

// HoldPlan holds group in ws as stopped by s.By at s.At, with the tasks s
// stopped. A plan already held keeps its first stop and adds the tasks this
// stop stopped; fresh says whether this call made the hold.
func (w TaskWrite) HoldPlan(ws, group string, s factory.TaskPlanStop) (factory.TaskPlanStop, bool, error) {
	holds, err := planHoldsIn(w.tx, ws)
	if err != nil {
		return factory.TaskPlanStop{}, false, err
	}
	held, had := holds[group]
	if had {
		s.By, s.At = held.By, held.At
		for _, id := range held.Stopped {
			if !slices.Contains(s.Stopped, id) {
				s.Stopped = append(s.Stopped, id)
			}
		}
	}
	if s.Stopped == nil {
		s.Stopped = []string{}
	}
	stopped, err := json.Marshal(s.Stopped)
	if err != nil {
		return factory.TaskPlanStop{}, false, err
	}
	if _, err := w.tx.Exec(`INSERT INTO task_plan_holds (ws, grp, by_id, by_name, at, stopped) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (ws, grp) DO UPDATE SET stopped = excluded.stopped`, ws, group, s.By.ID, s.By.Name, s.At, string(stopped)); err != nil {
		return factory.TaskPlanStop{}, false, err
	}
	return s, !had, nil
}

// LiftPlan ends group's hold in ws; a plan that was not held is left alone.
// lifted says whether there was a hold.
func (w TaskWrite) LiftPlan(ws, group string) (bool, error) {
	res, err := w.tx.Exec(`DELETE FROM task_plan_holds WHERE ws = ? AND grp = ?`, ws, group)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// PlanHolds are ws's held plans, by group id, as this transaction sees them.
func (w TaskWrite) PlanHolds(ws string) (map[string]factory.TaskPlanStop, error) {
	return planHoldsIn(w.tx, ws)
}

// PlanHolds are ws's held plans, by group id.
func (st *Store) PlanHolds(ws string) (map[string]factory.TaskPlanStop, error) {
	note("PlanHolds")
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return map[string]factory.TaskPlanStop{}, err
	}
	return planHoldsIn(db, ws)
}

func planHoldsIn(q rowQuerier, ws string) (map[string]factory.TaskPlanStop, error) {
	rows, err := q.Query(`SELECT grp, by_id, by_name, at, stopped FROM task_plan_holds WHERE ws = ?`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]factory.TaskPlanStop{}
	for rows.Next() {
		var group string
		var s factory.TaskPlanStop
		var stopped string
		if err := rows.Scan(&group, &s.By.ID, &s.By.Name, &s.At, &stopped); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(stopped), &s.Stopped); err != nil {
			return nil, err
		}
		out[group] = s
	}
	return out, rows.Err()
}

// FillPlanHolds writes each held plan's stop onto its tasks in all, and
// clears it from the rest. It is read-time only.
func FillPlanHolds(holds map[string]factory.TaskPlanStop, all []factory.WorkstreamTask) {
	for i := range all {
		all[i].PlanStopped = nil
		if g := all[i].Group; g != nil {
			if s, ok := holds[g.ID]; ok {
				all[i].PlanStopped = &s
			}
		}
	}
}
