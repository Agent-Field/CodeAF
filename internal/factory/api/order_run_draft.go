package api

// OrderRunDraft is GET /v1/workstreams/{id}/orders/{oid}/runs/{run}/draft:
// the exact pending run of a standing order, read-only, for the person to
// look at before they say Go. It is bound to one run of one order: Task is
// the task that run made and Ask the run's own "Run … now?".
//
// Reviewable is true only while that run waits on its Go (the task Needs and
// its open Ask is this run's). Once it has started, been skipped or finished,
// Reviewable is false and the same object names the task as history: the desk
// opens the task, not a draft. MayGo is whether the viewer may answer the Ask
// themselves; a viewer who may see the workstream but not answer still reads
// the draft.
type OrderRunDraft struct {
	Workstream string `json:"workstream"`
	Order      string `json:"order"`
	OrderTitle string `json:"order_title"`
	Run        int64  `json:"run"`
	Task       string `json:"task"`
	// TaskRev is the task's revision the draft was read at.
	TaskRev    int    `json:"task_rev"`
	Ask        string `json:"ask,omitempty"`
	State      string `json:"state"`
	Reviewable bool   `json:"reviewable"`
	MayGo      bool   `json:"may_go"`
	// Words are exactly what the run will be asked when it starts.
	Words   string `json:"words"`
	AskedAt string `json:"asked_at,omitempty"`
}
