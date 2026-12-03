package factory

// QKindSpendCap is a job paused at a monthly Factory cap of its repo, its team
// or the organization: the organization's model door refused its step's model
// calls. It is a spending limit to the person (NeedsSpendingLimit), answered
// yes (carry on once the cap is raised) or no (stop). Auto never answers it.
const QKindSpendCap = "spend_cap"

// SpendCapAsk is what a job paused at such a cap asks, after the cap's own
// sentence.
const SpendCapAsk = " · Carry on once the cap is raised, or stop?"

// SpendCapStop is a step the organization's model door stopped at a repo, team
// or organization monthly cap. Limit is the cap's kind (repo, team or org) and
// Words the door's sentence naming it. QuoteUSD is the quote of the call the
// door refused (0 when a billed call passed the cap): a yes runs the step
// again only once the caps leave room for it. The floor pauses the job and
// asks rather than failing the step.
type SpendCapStop struct {
	Limit, Words string
	QuoteUSD     float64
}

// SpendCapStill is the line a yes gets while a cap is still in the way.
const SpendCapStill = "Still paused: "

func (e SpendCapStop) Error() string { return e.Words }
