package factory

import "time"

// JobStart is the latest start of a job: who started it, how, and when. It is
// kept apart from [Item.Starter], which is ownership and can be cleared or
// set without anybody starting anything. nil on a job nobody has started
// since the factory began keeping it.
type JobStart struct {
	// By is the handle of the person the start was made for: the person who
	// pressed it, the setter of a schedule, the owner a rule started the job
	// as. Empty when the start names nobody: a rule start with no owner, or
	// a manager's start, whose chat does not say whose word it acted on.
	By  string    `json:"by,omitempty"`
	How string    `json:"how" enum:"hand,manager,rule,routing,allowance,schedule"`
	At  time.Time `json:"at"`
}

// How a job was started.
const (
	// StartByHand is a person's own start: the run button, or a job created to
	// start at once.
	StartByHand = "hand"
	// StartByManager is the job's manager starting it from its chat, on the
	// person's word.
	StartByManager = "manager"
	// StartByRule is the repository's start rules starting a job as it came in.
	StartByRule = "rule"
	// StartByRouting is a routing rule picking the job's pipeline and starting it.
	StartByRouting = "routing"
	// StartByAllowance is a go-ahead allowance starting the job without asking.
	StartByAllowance = "allowance"
	// StartBySchedule is a person's scheduled start firing.
	StartBySchedule = "schedule"
)

// StampStart keeps a start on the job, replacing any earlier one.
func StampStart(it *Item, by, how string, at time.Time) {
	it.StartedBy = &JobStart{By: NormalizeHandle(by), How: how, At: at}
}

// SpendPerson is whose a job's spend is: the person its latest start was made
// for, else who started it, then who took it, then its assignee. Its author
// is never it. EVERY PLACE THAT SAYS "MINE" ABOUT MONEY ASKS THIS ONE RULE:
// the organization's spending ledger, a phone's day, and the grant the
// Factory meter books a job's model calls under, so a person reads the same
// jobs as theirs wherever they look. It is not [Item.Person], which is who may
// run the job (the assignee first). "" is a job that is nobody's.
func SpendPerson(it Item) string {
	if it.StartedBy != nil {
		if by := NormalizeHandle(it.StartedBy.By); by != "" {
			return by
		}
	}
	for _, who := range []string{it.Starter, it.Taker, it.Assignee} {
		if who = NormalizeHandle(who); who != "" {
			return who
		}
	}
	return ""
}
