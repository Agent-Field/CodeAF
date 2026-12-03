package factory

// ActivityNotice is a person's durable notification and the source it opens.
type ActivityNotice struct {
	ID      string         `json:"id"`
	At      int64          `json:"at"`
	Title   string         `json:"title"`
	Source  string         `json:"source"`
	Preview string         `json:"preview,omitempty"`
	Target  ActivityTarget `json:"target"`
	Read    bool           `json:"read"`
}

type ActivityTarget struct {
	Kind   string `json:"kind"`
	WS     string `json:"ws,omitempty"`
	Object string `json:"object"`
	Sub    string `json:"sub,omitempty"`
}

type ActivityFeed struct {
	Notices []ActivityNotice `json:"notices"`
	More    bool             `json:"more"`
}

type ActivityUpdate struct {
	Notices []ActivityNotice `json:"notices,omitempty"`
	Read    string           `json:"read,omitempty"`
}
