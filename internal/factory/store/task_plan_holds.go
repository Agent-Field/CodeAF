package store

import (
	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A STOPPED PLAN'S HOLD (E2) ─────────────────────────────────────────────
//
// Stop the plan stops the task that is running and holds the rest: they stay
// up next and nothing of the plan starts by itself until a person starts the
// plan again. The hold is the plan's, never a task's, so a task's own word on
// starting (its Starts) is kept as it was and applies again once the hold is
// lifted. One row per held plan; Start all on the plan lifts it.

const taskPlanHoldsSchema = `
CREATE TABLE IF NOT EXISTS task_plan_holds (
	ws      TEXT NOT NULL,
	grp     TEXT NOT NULL,
	by_id   TEXT NOT NULL,
	by_name TEXT NOT NULL,
	at      TEXT NOT NULL,
	PRIMARY KEY (ws, grp)
);
`

// HoldPlan holds group in ws as stopped by by at at. A plan already held keeps
// its first stop; held says whether this call made the hold.
func (w TaskWrite) HoldPlan(ws, group string, by factory.PersonRef, at string) (factory.TaskPlanStop, bool, error) {
	res, err := w.tx.Exec(`INSERT OR IGNORE INTO task_plan_holds (ws, grp, by_id, by_name, at) VALUES (?, ?, ?, ?, ?)`, ws, group, by.ID, by.Name, at)
	if err != nil {
		return factory.TaskPlanStop{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return factory.TaskPlanStop{}, false, err
	}
	holds, err := planHoldsIn(w.tx, ws)
	return holds[group], n > 0, err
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
	rows, err := q.Query(`SELECT grp, by_id, by_name, at FROM task_plan_holds WHERE ws = ?`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]factory.TaskPlanStop{}
	for rows.Next() {
		var group string
		var s factory.TaskPlanStop
		if err := rows.Scan(&group, &s.By.ID, &s.By.Name, &s.At); err != nil {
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
