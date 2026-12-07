package session

import (
	"bytes"

	"github.com/Agent-Field/codeaf/internal/plandb"
)

// planTaskRead shares handles and trajectory projections within one listing.
// Its caller owns the plan gate and closes the handles after both projections.
type planTaskRead struct {
	stores       []*plandb.Store
	plan         *planState
	trajectories map[string]*planTrajectoryRead
	trees        map[*plandb.Store]*planIndex
}

// treeOf is store's task index, cloned and built once per listing: a listing
// of n run rows that asked each row's store again cloned the plan n times.
func (r *planTaskRead) treeOf(store *plandb.Store) *planIndex {
	if got, ok := r.trees[store]; ok {
		return got
	}
	got := newPlanIndex(store.Tasks())
	if r.trees == nil {
		r.trees = make(map[*plandb.Store]*planIndex)
	}
	r.trees[store] = got
	return got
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
