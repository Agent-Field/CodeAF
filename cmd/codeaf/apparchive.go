package main

import (
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/session"
	"sort"
)

func archivePreflight(id string) appwire.ArchivePreflight {
	return appwire.ArchivePreflight{ID: id, RunningWork: []appwire.ArchiveWork{}, RunningRuns: []appwire.ArchiveRun{},
		QueuedRuns: []appwire.ArchiveRun{}, OwnedTasks: []appwire.ArchiveTask{}, DependentOrders: []appwire.ArchiveOrderRef{}}
}

func (b *appBackend) archiveOwnedTasks(a *appAgent, id string) ([]appwire.ArchiveTask, error) {
	var transcript string
	b.locked(func() { transcript = a.transcript })
	if err := session.CheckTaskCheckpoint(transcript); err != nil {
		return nil, appEngineError(err)
	}
	tasks, err := b.listTasksHeld(a, id)
	if err != nil {
		return nil, err
	}
	out := []appwire.ArchiveTask{}
	for _, t := range tasks {
		if t.Proposed || t.YourCall || t.Paused || t.State == appwire.TaskQueued || t.State == appwire.TaskRunning || t.State == appwire.TaskUnverified {
			out = append(out, appwire.ArchiveTask{ID: t.ID, Title: t.Title, State: t.State})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (b *appBackend) AgentArchivePreflight(id string) (appwire.ArchivePreflight, error) {
	p := archivePreflight(id)
	a, end, err := b.findCrewReader(id)
	if err != nil {
		return p, err
	}
	defer end()
	p.OwnedTasks, err = b.archiveOwnedTasks(a, id)
	if err != nil {
		return p, err
	}
	b.locked(func() {
		if a.view.State == appwire.StateWorking || a.view.State == appwire.StateStarting {
			work := appwire.ArchiveWork{Kind: "turn"}
			if a.live != nil {
				work.Turn = a.live.turn
			}
			p.RunningWork = append(p.RunningWork, work)
		}
		if a.live != nil {
			for _, quick := range a.live.quicks {
				if quick.State == appwire.QuickRunning {
					p.RunningWork = append(p.RunningWork, appwire.ArchiveWork{ID: quick.ID, Kind: "quick"})
				}
			}
		}
	})
	for _, task := range p.OwnedTasks {
		if task.State == appwire.TaskRunning {
			p.RunningWork = append(p.RunningWork, appwire.ArchiveWork{ID: task.ID, Kind: "task"})
		}
	}
	processes, err := b.ListProcesses(id)
	if err != nil {
		return p, err
	}
	for _, process := range processes {
		if process.State == appwire.ProcessRunning {
			p.RunningWork = append(p.RunningWork, appwire.ArchiveWork{ID: process.ID, Kind: "process"})
		}
	}
	if b.orderStore == nil {
		return p, nil
	}
	store, err := b.ordersOf()
	if err != nil {
		return p, err
	}
	orders, err := store.List()
	if err != nil {
		return p, orderError(err)
	}
	linked := map[string]bool{}
	for _, order := range orders {
		if orderAgent(order) != id {
			continue
		}
		view := orderView(nil, order, b.now())
		p.DependentOrders = append(p.DependentOrders, appwire.ArchiveOrderRef{ID: order.ID, Title: order.Title, State: view.State})
		linked[order.ID] = true
	}
	runs, err := store.Active()
	if err != nil {
		return p, orderError(err)
	}
	for _, run := range runs {
		if linked[run.AutomationID] {
			addArchiveRun(&p, run)
		}
	}
	return p, nil
}

func addArchiveRun(p *appwire.ArchivePreflight, run automation.Run) {
	row := appwire.ArchiveRun{ID: run.ID, Order: run.AutomationID, Phase: string(run.Phase)}
	if run.Phase == automation.PhaseRunning {
		p.RunningRuns = append(p.RunningRuns, row)
	} else {
		p.QueuedRuns = append(p.QueuedRuns, row)
	}
}

func (b *appBackend) OrderArchivePreflight(id string) (appwire.ArchivePreflight, error) {
	p := archivePreflight(id)
	store, err := b.ordersOf()
	if err != nil {
		return p, err
	}
	order, err := store.Get(id)
	if err != nil {
		return p, orderError(err)
	}
	p.Rev = order.Revision
	runs, err := store.ActiveForOrder(id)
	if err != nil {
		return p, orderError(err)
	}
	for _, run := range runs {
		addArchiveRun(&p, run)
	}
	return p, nil
}

func (b *appBackend) ArchiveOrder(id string, rev int64) (appwire.Order, error) {
	store, err := b.ordersOf()
	if err != nil {
		return appwire.Order{}, err
	}
	if _, err = store.Archive(id, rev); err != nil {
		return appwire.Order{}, orderError(err)
	}
	return b.sayOrder(store, id)
}

func (b *appBackend) checkAgentArchive(a *appAgent, id string) error {
	tasks, err := b.archiveOwnedTasks(a, id)
	if err != nil {
		return err
	}
	if len(tasks) != 0 {
		return appwire.Errorf(appwire.CodeConflict, "finish or resolve the agent's outstanding tasks before archiving it")
	}
	return nil
}
