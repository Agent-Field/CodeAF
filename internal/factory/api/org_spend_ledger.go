package api

// OrgSpendLedger is GET /v1/org/spend/ledger?month=YYYY-MM: the
// organization's spending for one UTC calendar month, row by row, with its
// totals by person and by job. The operator reads everyone's rows
// (Everyone), as only the operator reads what each person's space spends;
// anyone else reads only their own. A row from a person's own space names neither its project nor
// its chat: what a space holds stays its person's.
type OrgSpendLedger struct {
	Month    string  `json:"month"`
	Everyone bool    `json:"everyone"`
	SpentUSD float64 `json:"spent_usd"`
	// Rows are the newest OrgSpendRowsMost, newest first; More counts the
	// older ones left out. People and Jobs count every row.
	Rows   []OrgSpendRow    `json:"rows"`
	More   int              `json:"more,omitempty"`
	People []OrgSpendPerson `json:"people"`
	Jobs   []OrgSpendJob    `json:"jobs"`
}

// OrgSpendRowsMost is the most rows one ledger read answers.
const OrgSpendRowsMost = 500

// The kinds of an [OrgSpendRow].
const (
	OrgSpendKindAgent = "agent"
	OrgSpendKindChat  = "chat"
	OrgSpendKindJob   = "job"
)

// OrgSpendRow is one charge. Kind is "agent" (a project agent's turn),
// "chat" (any other receipt a project or space kept) or "job" (a Factory
// job's spend, placed in the month the Factory ledger places it). Project,
// Chat and a receipt's Job are absent on a row from a person's space, and on
// a row about another person's work that a reader who is not the operator
// could not open (a project they cannot see, a chat they may not view).
type OrgSpendRow struct {
	At      string  `json:"at"`
	Person  string  `json:"person,omitempty"`
	Kind    string  `json:"kind" enum:"agent,chat,job"`
	USD     float64 `json:"usd"`
	Project string  `json:"project,omitempty"`
	Chat    string  `json:"chat,omitempty"`
	Job     int     `json:"job,omitempty"`
	Title   string  `json:"title,omitempty"`
}

// OrgSpendPerson is one person's month, most first.
type OrgSpendPerson struct {
	Person string  `json:"person"`
	Name   string  `json:"name,omitempty"`
	USD    float64 `json:"usd"`
}

// OrgSpendJob is one Factory job's month, most first. Title is absent for
// a job the reader may not see.
type OrgSpendJob struct {
	Job    int     `json:"job"`
	Title  string  `json:"title,omitempty"`
	Person string  `json:"person,omitempty"`
	USD    float64 `json:"usd"`
}
