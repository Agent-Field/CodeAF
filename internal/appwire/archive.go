package appwire

// FeatureArchivePreflight advertises single-agent and standing-order preflight.
const FeatureArchivePreflight = "archive_preflight"

func withArchivePreflightFeature(h Hello, e Engine) Hello {
	if _, ok := e.(archivePreviewer); ok {
		return withFeature(h, FeatureArchivePreflight)
	}
	return h
}

// ArchiveWork identifies live work associated with the archive target.
type ArchiveWork struct {
	ID   string `json:"id,omitempty"`
	Turn uint64 `json:"turn,omitempty"`
	Kind string `json:"kind" enum:"turn,task,quick,process"`
}

// ArchiveOrderRef is an order linked to the target agent as its origin.
type ArchiveOrderRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

// ArchiveRun is a standing order's outstanding run.
type ArchiveRun struct {
	ID    int64  `json:"id"`
	Order string `json:"order"`
	Phase string `json:"phase" enum:"running,queued,asking"`
}

// ArchiveTask is a conversation task that still needs its owner.
type ArchiveTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

// ArchivePreflight describes the target at the time of the read. Rev is
// present for orders, whose settings support optimistic concurrency.
type ArchivePreflight struct {
	ID              string            `json:"id"`
	Rev             int64             `json:"rev,omitempty"`
	RunningWork     []ArchiveWork     `json:"running_work"`
	RunningRuns     []ArchiveRun      `json:"running_runs"`
	QueuedRuns      []ArchiveRun      `json:"queued_runs"`
	OwnedTasks      []ArchiveTask     `json:"owned_tasks"`
	DependentOrders []ArchiveOrderRef `json:"dependent_orders"`
}

type OrderArchiveParams struct {
	ID  string `json:"id"`
	Rev int64  `json:"rev"`
}

type archivePreviewer interface {
	AgentArchivePreflight(string) (ArchivePreflight, error)
	OrderArchivePreflight(string) (ArchivePreflight, error)
	ArchiveOrder(string, int64) (Order, error)
}

func archivePreviewMethod(call func(archivePreviewer, string) (ArchivePreflight, error)) method {
	return typed(func(e Engine, p IDParams) (*ArchivePreflight, error) {
		door, ok := e.(archivePreviewer)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "archive preflight is unavailable")
		}
		if _, err := required("id", p.ID); err != nil {
			return nil, err
		}
		out, err := call(door, p.ID)
		return &out, err
	})
}

func init() {
	methods["agents.archive_preflight"] = archivePreviewMethod(archivePreviewer.AgentArchivePreflight)
	methods["orders.archive_preflight"] = archivePreviewMethod(archivePreviewer.OrderArchivePreflight)
	methods["orders.archive"] = typed(func(e Engine, p OrderArchiveParams) (*OrderResult, error) {
		door, ok := e.(archivePreviewer)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "order archive is unavailable")
		}
		if _, err := required("id", p.ID); err != nil {
			return nil, err
		}
		if p.Rev < 1 {
			return nil, Errorf(CodeBadParams, "rev is required")
		}
		return orderResult(door.ArchiveOrder(p.ID, p.Rev))
	})
}
