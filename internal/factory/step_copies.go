package factory

import "reflect"

// StepCopies is how far a fanned-out step's copies have got: of the Total
// copies the step's conversation handed out as tasks in its latest round,
// Done have finished, however each ended. It is recorded as the runner sees
// copies start and end ([SetStepCopies]); a step that handed out none, and
// every step recorded before it was kept, has none.
type StepCopies struct {
	Done  int `json:"done"`
	Total int `json:"total"`
	// Each is every copy, in the order the conversation handed them out:
	// its title, its plain word and what its worker's own test runs said
	// ([CopyTests]). Absent on copies recorded before it was kept, and in a
	// worker's report to a factory that does not admit it.
	Each []CopyTests `json:"each,omitempty"`
}

// CopyTests is one fanned-out copy: its title, its state in the plain words
// every task row says (working, finishing, done, incomplete, your call…), and
// per test command its worker ran the outcomes that run's own output stated
// ([TestCounts]); none when it ran no test that stated outcomes. They are the
// copy's receipts, never a verdict.
type CopyTests struct {
	Title string       `json:"title"`
	State string       `json:"state"`
	Tests []TestCounts `json:"tests,omitempty"`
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
	if ph.Copies != nil && reflect.DeepEqual(*ph.Copies, c) {
		return false
	}
	ph.Copies = &c
	return true
}
