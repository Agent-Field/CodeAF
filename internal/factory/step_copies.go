package factory

// StepCopies is how far a fanned-out step's copies have got: of the Total
// copies the step's conversation handed out as tasks in its latest round,
// Done have finished, however each ended. It is recorded as the runner sees
// copies start and end ([SetStepCopies]); a step that handed out none, and
// every step recorded before it was kept, has none.
type StepCopies struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// SetStepCopies records c on the phase at index while that phase runs round,
// and says whether it wrote. A phase that moved on or is in another round
// keeps what it had, so a late reading of an earlier round cannot overwrite
// it. A reading of no copies writes nothing: the step has not fanned out, or
// not yet.
func SetStepCopies(it *Item, index, round int, c StepCopies) bool {
	if it == nil || it.Stream == nil || index < 0 || index >= len(it.Stream.Phases) || c.Total <= 0 {
		return false
	}
	ph := &it.Stream.Phases[index]
	if ph.State != PhaseRunning || ph.Round != round {
		return false
	}
	if c.Done > c.Total {
		c.Done = c.Total
	}
	if ph.Copies != nil && *ph.Copies == c {
		return false
	}
	ph.Copies = &c
	return true
}
