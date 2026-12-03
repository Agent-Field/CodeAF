package session

import (
	"bytes"

	"github.com/Agent-Field/codeaf/internal/plandb"
)

// planTaskRead shares handles and their read results within one listing.
// Its caller owns the plan gate and closes the handles after both projections.
type planTaskRead struct {
	stores       []*plandb.Store
	plan         *planState
	tasksByStore map[*plandb.Store]runTaskIndex
	trajectories map[string]*planTrajectoryRead
}

// runTasks indexes each store once because every row needs only its own run.
func (r *planTaskRead) runTasks(store *plandb.Store, root string) []*plandb.Task {
	index, ok := r.tasksByStore[store]
	if !ok {
		index = indexRunTasks(store.Tasks())
		if r.tasksByStore == nil {
			r.tasksByStore = make(map[*plandb.Store]runTaskIndex)
		}
		r.tasksByStore[store] = index
	}
	return index.tasks(root)
}

// trajectory reads each path once. App run rows are projected before plan rows,
// so their step facts are requested on the first read of any shared path.
func (r *planTaskRead) trajectory(path string, withAppSteps bool) *planTrajectoryRead {
	if got, ok := r.trajectories[path]; ok {
		return got
	}
	data, _ := readPlanTrajectoryFile(path)
	got := &planTrajectoryRead{steps: len(parsePlanTrajectory(data))}
	if withAppSteps {
		got.app, got.reads = parseAppTrajectorySteps(bytes.NewReader(data), appTaskStepsMax)
	}
	if r.trajectories == nil {
		r.trajectories = make(map[string]*planTrajectoryRead)
	}
	r.trajectories[path] = got
	return got
}

// Only counts and requested app facts survive a read; raw files and complete
// plan steps become collectible before the next task. Both parsers retain their
// distinct line limits and tolerated record formats.
type planTrajectoryRead struct {
	steps int
	app   []AppTaskStep
	reads map[string]int
}
